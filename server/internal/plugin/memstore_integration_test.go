package plugin

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"omnigate/internal/platform/db"
	"omnigate/internal/platform/db/dbtest"
	"omnigate/internal/plugin/engine"
)

func TestMemoryStorage(t *testing.T) {
	ctx := context.Background()
	pool := dbtest.Open(t)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	user, pid, cid := uuid.New(), uuid.New(), uuid.New()
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO users (id, display_name, role) VALUES ($1, 'u', 'user')`, []any{user}},
		{`INSERT INTO plugins (id, plugin_key, name, source) VALUES ($1, 'acme.mem', 'm', 'editor')`, []any{pid}},
		{`INSERT INTO channels (id, owner_id, name, type, base_url) VALUES ($1, $2, 'c', 'openai', 'https://x.test')`, []any{cid, user}},
	} {
		if _, err := pool.Exec(ctx, q.sql, q.args...); err != nil {
			t.Fatal(err)
		}
	}
	quota := StorageQuota{MaxKeys: 2, MaxBytes: 40, Mode: StorageMemory}
	open := func(p *db.DB) (*Service, *memStorage) {
		s := NewService(p, nil, log, engine.Config{})
		return s, &memStorage{svc: s, key: memKey{pid, cid}, quota: quota}
	}
	a, sa := open(pool)
	b, sb := open(pool)
	set := func(st *memStorage, k, v string) {
		t.Helper()
		if err := st.Set(ctx, k, json.RawMessage(v)); err != nil {
			t.Fatal(err)
		}
	}
	want := func(st *memStorage, k, v string) {
		t.Helper()
		got, ok, err := st.Get(ctx, k)
		if err != nil || ok != (v != "") || strings.ReplaceAll(string(got), " ", "") != v {
			t.Errorf("%s = %q %v %v, want %q", k, got, ok, err, v)
		}
	}
	flush := func(s *Service) {
		t.Helper()
		if err := s.FlushStorage(ctx); err != nil {
			t.Fatal(err)
		}
	}
	want(sb, "k", "")
	set(sa, "k", `{"v":1}`)
	want(sa, "k", `{"v":1}`)

	// Written back later, and seen by another instance after its refresh.
	count := func() (n int) {
		t.Helper()
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM plugin_storage WHERE plugin_id = $1`, pid).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	if count() != 0 {
		t.Error("written before the flush")
	}
	flush(a)
	if count() != 1 {
		t.Error("not written by the flush")
	}
	b.refreshStores(ctx, time.Now())
	want(sb, "k", "")
	b.refreshStores(ctx, time.Now().Add(memReloadEvery))
	want(sb, "k", `{"v":1}`)

	// Pending changes survive a refresh.
	set(sb, "own", `1`)
	if err := sb.Delete(ctx, "k"); err != nil {
		t.Fatal(err)
	}
	b.refreshStores(ctx, time.Now().Add(memReloadEvery))
	want(sb, "own", `1`)
	want(sb, "k", "")
	flush(b)
	_, sc := open(pool)
	want(sc, "own", `1`)
	want(sc, "k", "")

	// Quota and limits.
	set(sc, "two", `2`)
	for k, v := range map[string]string{"three": `3`, "two": `"` + strings.Repeat("x", 50) + `"`, "": `1`, "nul": `"\u0000"`, strings.Repeat("k", 201): `1`} {
		if sc.Set(ctx, k, json.RawMessage(v)) == nil {
			t.Errorf("Set(%.10q, %.10q) accepted", k, v)
		}
	}

	// Idle stores are dropped, but never with pending changes.
	set(sa, "late", `5`)
	later := time.Now().Add(memIdle + time.Minute)
	a.refreshStores(ctx, later)
	if len(a.stores()) != 1 {
		t.Fatal("a store with pending changes was dropped")
	}
	flush(a)
	a.refreshStores(ctx, later)
	if len(a.stores()) != 0 {
		t.Fatal("the idle store was kept")
	}
	want(sa, "late", `5`)

	// The writes of a deleted channel vanish without an error.
	set(sa, "late", `6`)
	if _, err := pool.Exec(ctx, `DELETE FROM channels WHERE id = $1`, cid); err != nil {
		t.Fatal(err)
	}
	flush(a)
	if count() != 0 {
		t.Error("storage of a deleted channel")
	}
}
