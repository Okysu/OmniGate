package plugin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
)

// Memory-backed og.storage (permissions.storage.mode "memory",
// docs/contracts/plugin-route-handlers.md §5): the keys of a (plugin, channel)
// pair are loaded once; writes reach the database in batches.

// StorageMemory is the memory mode of permissions.storage.
const StorageMemory = "memory"

const (
	memFlushEvery  = time.Second
	memReloadEvery = 30 * time.Second // when writes of other instances show up
	memIdle        = 10 * time.Minute
)

type memKey struct{ plugin, channel uuid.UUID }

// memStore holds the keys of one plugin on one channel.
type memStore struct {
	io sync.Mutex // serializes database access; taken before mu

	mu       sync.Mutex
	loaded   bool
	gone     bool // evicted: use a new store
	values   map[string]json.RawMessage
	dirty    map[string]bool // keys to write (absent from values = delete)
	loadedAt time.Time
	usedAt   time.Time
}

// memStorage is the og.storage of one call.
type memStorage struct {
	svc   *Service
	key   memKey
	quota StorageQuota
}

// with runs f on the loaded store of the pair, holding its lock.
func (st *memStorage) with(ctx context.Context, f func(*memStore) error) error {
	for {
		m := st.svc.memStore(st.key)
		m.mu.Lock()
		if m.gone {
			m.mu.Unlock()
			continue
		}
		if !m.loaded {
			m.mu.Unlock()
			if err := st.svc.reloadStore(ctx, st.key, m, true); err != nil {
				return err
			}
			continue
		}
		m.usedAt = time.Now()
		err := f(m)
		m.mu.Unlock()
		return err
	}
}

func (st *memStorage) Get(ctx context.Context, key string) (v json.RawMessage, ok bool, err error) {
	err = st.with(ctx, func(m *memStore) error {
		v, ok = m.values[key]
		return nil
	})
	return v, ok, err
}

func (st *memStorage) Set(ctx context.Context, key string, value json.RawMessage) error {
	if len(key) == 0 || len(key) > 200 {
		return errors.New("存储键长度应为 1–200")
	}
	if strings.ContainsRune(key, 0) || strings.Contains(string(value), `\u0000`) {
		// PostgreSQL cannot store it, and nobody would see a later failure.
		return errors.New("存储内容不能包含空字符")
	}
	return st.with(ctx, func(m *memStore) error {
		size := len(value)
		for k, v := range m.values {
			if k != key {
				size += len(v)
			}
		}
		keys := len(m.values)
		if _, ok := m.values[key]; !ok {
			keys++
		}
		if keys > st.quota.MaxKeys || size > st.quota.MaxBytes {
			return fmt.Errorf("超出存储配额（%d 个键 / %d 字节）", st.quota.MaxKeys, st.quota.MaxBytes)
		}
		m.values[key], m.dirty[key] = value, true
		return nil
	})
}

func (st *memStorage) Delete(ctx context.Context, key string) error {
	return st.with(ctx, func(m *memStore) error {
		if _, ok := m.values[key]; ok {
			delete(m.values, key)
			m.dirty[key] = true
		}
		return nil
	})
}

func (s *Service) memStore(k memKey) *memStore {
	s.memMu.Lock()
	defer s.memMu.Unlock()
	m := s.mem[k]
	if m == nil {
		m = &memStore{dirty: map[string]bool{}, usedAt: time.Now()}
		s.mem[k] = m
	}
	return m
}

// reloadStore reads the pair's keys; unwritten changes win over the database.
func (s *Service) reloadStore(ctx context.Context, k memKey, m *memStore, first bool) error {
	m.io.Lock()
	defer m.io.Unlock()
	if first {
		m.mu.Lock()
		done := m.loaded
		m.mu.Unlock()
		if done {
			return nil
		}
	}
	rows, err := s.pool.Query(ctx, `SELECT key, value FROM plugin_storage WHERE plugin_id = $1 AND channel_id = $2`, k.plugin, k.channel)
	if err != nil {
		return err
	}
	defer rows.Close()
	values := map[string]json.RawMessage{}
	for rows.Next() {
		var key string
		var v []byte
		if err := rows.Scan(&key, &v); err != nil {
			return err
		}
		values[key] = v
	}
	if err := rows.Err(); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for key := range m.dirty {
		if v, ok := m.values[key]; ok {
			values[key] = v
		} else {
			delete(values, key)
		}
	}
	m.values, m.loaded, m.loadedAt = values, true, time.Now()
	return nil
}

// flushStore writes the pending changes; failed keys stay pending.
func (s *Service) flushStore(ctx context.Context, k memKey, m *memStore) error {
	m.io.Lock()
	defer m.io.Unlock()
	m.mu.Lock()
	dirty := m.dirty
	if len(dirty) == 0 {
		m.mu.Unlock()
		return nil
	}
	values := maps.Clone(m.values)
	m.dirty = map[string]bool{}
	m.mu.Unlock()
	var failed error
	for key := range dirty {
		var err error
		if v, ok := values[key]; ok {
			// A deleted plugin or channel keeps nothing.
			_, err = s.pool.Exec(ctx, `INSERT INTO plugin_storage (plugin_id, channel_id, key, value)
				SELECT p.id, c.id, $3, $4 FROM plugins p, channels c WHERE p.id = $1 AND c.id = $2
				ON CONFLICT (plugin_id, channel_id, key) DO UPDATE SET value = EXCLUDED.value, updated_at = now()`, k.plugin, k.channel, key, []byte(v))
		} else {
			_, err = s.pool.Exec(ctx, `DELETE FROM plugin_storage WHERE plugin_id = $1 AND channel_id = $2 AND key = $3`, k.plugin, k.channel, key)
		}
		if err != nil {
			failed = err
			m.mu.Lock()
			m.dirty[key] = true
			m.mu.Unlock()
		}
	}
	return failed
}

func (s *Service) stores() map[memKey]*memStore {
	s.memMu.Lock()
	defer s.memMu.Unlock()
	return maps.Clone(s.mem)
}

// FlushStorage writes the pending changes of every memory store.
func (s *Service) FlushStorage(ctx context.Context) error {
	var failed error
	for k, m := range s.stores() {
		if err := s.flushStore(ctx, k, m); err != nil {
			failed = err
		}
	}
	return failed
}

// RunStorage writes changes back about once a second, picks up those of other
// instances and drops idle stores. The caller flushes once more on exit.
func (s *Service) RunStorage(ctx context.Context) {
	t := time.NewTicker(memFlushEvery)
	defer t.Stop()
	var failing bool
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-t.C:
			err := s.FlushStorage(ctx)
			if err != nil && !failing && ctx.Err() == nil {
				s.log.Error("plugin storage not written: retrying", "err", err)
			}
			failing = err != nil
			s.refreshStores(ctx, now)
		}
	}
}

func (s *Service) refreshStores(ctx context.Context, now time.Time) {
	for k, m := range s.stores() {
		m.mu.Lock()
		idle := now.Sub(m.usedAt) > memIdle && len(m.dirty) == 0
		m.gone = m.gone || idle
		stale := m.loaded && !idle && now.Sub(m.loadedAt) >= memReloadEvery
		m.mu.Unlock()
		switch {
		case idle:
			s.memMu.Lock()
			if s.mem[k] == m {
				delete(s.mem, k)
			}
			s.memMu.Unlock()
		case stale:
			if err := s.reloadStore(ctx, k, m, false); err != nil && ctx.Err() == nil {
				s.log.Warn("plugin storage not refreshed", "err", err)
			}
		}
	}
}

// scratchStorage lives for one dry run.
type scratchStorage struct {
	values map[string]json.RawMessage
}

func (st *scratchStorage) Get(_ context.Context, key string) (json.RawMessage, bool, error) {
	v, ok := st.values[key]
	return v, ok, nil
}

func (st *scratchStorage) Set(_ context.Context, key string, value json.RawMessage) error {
	st.values[key] = value
	return nil
}

func (st *scratchStorage) Delete(_ context.Context, key string) error {
	delete(st.values, key)
	return nil
}
