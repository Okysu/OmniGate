package requestlog_test

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"omnigate/internal/auth"
	"omnigate/internal/authz"
	"omnigate/internal/identity"
	"omnigate/internal/platform/db/dbtest"
	"omnigate/internal/protocol"
	"omnigate/internal/requestlog"
)

// Statistics must read the same before and after the logs behind them are
// removed, however often retention runs and wherever its cutoff falls.
func TestUsageSurvivesRetention(t *testing.T) {
	d := dbtest.Open(t)
	ctx := context.Background()
	w := requestlog.NewWriter(d, slog.New(slog.NewTextHandler(io.Discard, nil)))
	alice, bob, key, channel := uuid.New(), uuid.New(), uuid.New(), uuid.New()
	for i, id := range []uuid.UUID{alice, bob} {
		if _, err := d.Exec(ctx, "INSERT INTO users (id, display_name, role, status, created_at) VALUES ($1, $2, 'user', 'active', $3)", id, []string{"alice", "bob"}[i], time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)); err != nil {
			t.Fatal(err)
		}
	}
	add := func(user uuid.UUID, at, model string, status int, mod func(*requestlog.Entry)) {
		t.Helper()
		ts, err := time.Parse(time.RFC3339, at)
		if err != nil {
			t.Fatal(err)
		}
		client := "claude-code"
		e := &requestlog.Entry{ID: uuid.New(), RequestID: uuid.NewString(), StartedAt: ts, Method: "POST", Inbound: "openai.chat", Model: model, UserID: &user,
			KeyID: &key, ChannelID: &channel, StatusCode: status, Client: &client, Charge: 5, QuotaCharge: 7,
			Usage: protocol.Usage{Input: 100, Output: 20, CacheRead: 300, CacheWrite: 1, Images: 1}}
		if mod != nil {
			mod(e)
		}
		w.Add(e)
	}
	add(alice, "2026-03-01T19:30:00Z", "m1", 200, nil) // 03:30 on 2 March in UTC+8
	add(alice, "2026-03-02T02:00:00Z", "m1", 200, nil)
	add(alice, "2026-03-02T23:59:00Z", "m2", 502, nil)
	add(alice, "2026-03-03T05:00:00Z", "m1", 429, nil)
	add(alice, "2026-03-03T06:00:00Z", "m2", 200, func(e *requestlog.Entry) { e.KeyID, e.ChannelID, e.Client = nil, nil, nil })
	add(alice, "2026-03-03T07:00:00Z", "", 200, func(e *requestlog.Entry) { e.Inbound = "gateway.models" })
	add(bob, "2026-03-02T02:00:00Z", "m1", 200, nil)
	if err := w.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	for _, day := range []string{"2026-02-28", "2026-03-02"} {
		if _, err := d.Exec(ctx, "INSERT INTO lottery_days (user_id, day, spent_nano, earned) VALUES ($1, $2, 1500000000, $3)", alice, day, false); err != nil {
			t.Fatal(err)
		}
	}

	r := chi.NewRouter()
	h := requestlog.NewHandler(d)
	h.Routes(r)
	get := func(user uuid.UUID, role identity.Role, path string) string {
		t.Helper()
		req := httptest.NewRequest("GET", path, nil)
		req = req.WithContext(auth.WithPrincipal(req.Context(), &authz.Principal{UserID: user, Role: role}))
		rec := httptest.NewRecorder()
		r.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s = %d %s", path, rec.Code, rec.Body)
		}
		return rec.Body.String()
	}
	read := func() [6]string {
		return [6]string{
			get(alice, identity.RoleUser, "/stats/usage"),
			get(alice, identity.RoleUser, "/stats/usage?from=2026-03-02&to=2026-03-02"),
			get(bob, identity.RoleUser, "/stats/usage?userId="+alice.String()), // not honoured
			get(bob, identity.RoleSystemAdmin, "/stats/usage"),
			get(bob, identity.RoleSystemAdmin, "/stats/usage?userId="+alice.String()+"&keyId="+key.String()),
			get(alice, identity.RoleUser, "/stats/report?year=2026"),
		}
	}
	before := read()

	type sums struct {
		Totals struct {
			Requests, Errors, Rejected, TotalTokens, CacheReadTokens, Images int64
			Charge                                                           string
			Cost                                                             *string
		}
		Daily, ByModel, ByKey []map[string]any
	}
	var got [5]sums
	for i := range got {
		if err := json.Unmarshal([]byte(before[i]), &got[i]); err != nil {
			t.Fatal(err)
		}
	}
	own := got[0]
	if own.Totals.Requests != 5 || own.Totals.Errors != 1 || own.Totals.Rejected != 1 || own.Totals.TotalTokens != 5*421 || own.Totals.CacheReadTokens != 1500 ||
		own.Totals.Images != 5 || own.Totals.Charge != "0.000000025" || own.Totals.Cost != nil || len(own.Daily) != 3 || len(own.ByModel) != 2 || len(own.ByKey) != 2 {
		t.Fatalf("own usage: %s", before[0])
	}
	if got[1].Totals.Requests != 2 || got[2].Totals.Requests != 1 || got[3].Totals.Requests != 6 || got[3].Totals.Cost == nil || got[4].Totals.Requests != 4 {
		t.Fatalf("scopes: %v", before[1:5])
	}
	var rep requestlog.Report
	if err := json.Unmarshal([]byte(before[5]), &rep); err != nil {
		t.Fatal(err)
	}
	if rep.Requests != 3 || rep.Tokens != 3*421 || rep.ActiveDays != 3 || rep.Streak != 2 || rep.NightDays != 1 || rep.LatestNight == nil || rep.LatestNight.Hour() != 3 ||
		rep.Hours[3] != 1 || rep.Hours[10] != 1 || rep.Hours[14] != 1 || rep.Spent != "3" || rep.ModelCount != 2 || rep.Models[0].Name != "m1" || rep.Models[0].Requests != 2 ||
		len(rep.Clients) != 1 || rep.Clients[0].Requests != 2 || rep.DetailSince == nil || *rep.DetailSince != "2026-03-02" || rep.Beats != nil {
		t.Fatalf("report: %s", before[5])
	}
	facts, err := h.ReportFacts(ctx, alice, 2026)
	if err != nil || !strings.Contains(facts, "3月2日凌晨 3 点") || strings.Contains(facts, alice.String()) {
		t.Fatalf("facts = %s %v", facts, err)
	}
	if facts, err = h.ReportFacts(ctx, bob, 2025); err != nil || facts != "" {
		t.Fatalf("facts without usage = %q %v", facts, err)
	}

	// The cutoffs fall inside a day, and the last one is after all logs.
	for _, now := range []string{"2026-03-12T01:00:00Z", "2026-03-12T01:00:00Z", "2026-03-13T00:00:00Z", "2026-06-01T00:00:00Z"} {
		at, _ := time.Parse(time.RFC3339, now)
		if _, err := requestlog.Prune(ctx, d, at, 10); err != nil {
			t.Fatal(err)
		}
		if after := read(); after != before {
			t.Fatalf("usage changed after pruning at %s:\n%v\n%v", now, before, after)
		}
	}
	var left int
	if err := d.QueryRow(ctx, "SELECT count(*) FROM request_logs").Scan(&left); err != nil || left != 0 {
		t.Fatalf("logs left = %d %v", left, err)
	}
	// A late log for an archived day adds up, too.
	add(alice, "2026-03-02T02:30:00Z", "m1", 200, nil)
	if err := w.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if s := get(alice, identity.RoleUser, "/stats/usage"); !strings.Contains(s, `"totals":{"requests":6,`) {
			t.Fatal(s)
		}
		if _, err := requestlog.Prune(ctx, d, time.Date(2026, 6, 1, 0, 0, 0, 0, time.UTC), 10); err != nil {
			t.Fatal(err)
		}
	}
}
