package subscription

import (
	"reflect"
	"testing"
	"time"

	"github.com/google/uuid"

	"omnigate/internal/identity"
	"omnigate/internal/protocol"
)

func TestAdjustResetTimeHTTP(t *testing.T) {
	f := newFixture(t)
	h := newHTTP(t, f)
	admin, u := f.user(identity.RoleSystemAdmin), f.user(identity.RoleUser)
	week := weeklySession("10")
	week.ID, week.Window.Duration = "custom", "168h"
	p := f.plan(PlanInput{Rules: []Rule{sessionRule("1"), week, monthlyRule("20")}})
	v, _ := f.grant(u.ID, p.ID, 1)
	f.record(v.ID, "m", protocol.Usage{}, "0", f.now)
	original := f.rulesOf(u.ID, v.ID)
	f.now = f.now.Add(time.Hour)
	const path = "/api/admin/billing/subscriptions/adjust-reset-time"
	target := map[string]any{"ids": []uuid.UUID{v.ID}}
	body := map[string]any{"target": target, "kind": "5h", "resetAt": "2026-10-09T00:00:00+08:00"}
	if code, _ := h.do(u, identity.RoleUser, "POST", path, body); code != 403 {
		t.Fatalf("non-admin: %d", code)
	}
	for _, invalid := range []map[string]any{
		{"kind": "5h", "offsetMinutes": 0}, {"kind": "other", "offsetMinutes": 1},
		{"kind": "both"}, {"kind": "weekly", "offsetMinutes": 5, "includeUnstarted": true},
		{"kind": "weekly", "resetAt": f.now}, {"kind": "weekly", "resetAt": f.now.Add(time.Hour), "offsetMinutes": 10},
		{"kind": "5h", "resetAt": "2026-10-09 00:00"}, {"kind": "5h", "offsetMinutes": 999999999},
	} {
		invalid["target"] = target
		if code, _ := h.do(admin, identity.RoleSystemAdmin, "POST", path, invalid); code != 422 {
			t.Fatalf("invalid input %+v: %d", invalid, code)
		}
	}
	code, res := h.do(admin, identity.RoleSystemAdmin, "POST", path+"?dryRun=true", body)
	if code != 200 || res["affected"] != float64(1) || res["changedRules"] != float64(1) || res["previewKey"] == nil {
		t.Fatalf("preview %d %+v", code, res)
	}
	if !reflect.DeepEqual(original, f.rulesOf(u.ID, v.ID)) {
		t.Fatal("preview changed usage")
	}
	body["previewKey"] = res["previewKey"]
	if code, res = h.do(admin, identity.RoleSystemAdmin, "POST", path, body); code != 200 || res["affected"] != float64(1) {
		t.Fatalf("submit %d %+v", code, res)
	}
	if code, _ = h.do(admin, identity.RoleSystemAdmin, "POST", path, body); code != 409 {
		t.Fatalf("stale preview: %d", code)
	}
	until := time.Date(2026, 10, 8, 16, 0, 0, 0, time.UTC)
	rule := original["5h"]
	rule.ResetsAt = &until
	original["5h"] = rule
	if got := f.rulesOf(u.ID, v.ID); !reflect.DeepEqual(original, got) {
		t.Fatalf("usage changed %+v", got)
	}
	if got, err := f.svc.Get(f.ctx, v.ID); err != nil || !got.EndsAt.Equal(v.EndsAt) || !got.StartsAt.Equal(v.StartsAt) {
		t.Fatalf("subscription changed %v %v", got, err)
	}
	f.now = until.Add(-time.Minute) // past the original 5h boundary
	if d := f.decide(u.ID, "m", f.now); d.Blocked == nil || d.Blocked.RetryAfter != time.Minute {
		t.Fatalf("wrong retry %+v", d)
	}
	f.reset(v.ID, []string{"5h"})
	if got := f.rulesOf(u.ID, v.ID)["5h"]; got.Used != "0" || !got.ResetsAt.Equal(until) {
		t.Fatalf("reset changed override: %+v", got)
	}
	f.record(v.ID, "m", protocol.Usage{}, "0", f.now)
	if got := f.rulesOf(u.ID, v.ID)["5h"]; got.Used != "1" || !got.ResetsAt.Equal(until) {
		t.Fatalf("settlement lost override: %+v", got)
	}
	f.now = until
	if d := f.decide(u.ID, "m", f.now); d.Blocked != nil || d.SubscriptionID == nil {
		t.Fatalf("still blocked at adjusted time: %+v", d)
	}
	f.record(v.ID, "m", protocol.Usage{}, "0", f.now)
	if got := f.rulesOf(u.ID, v.ID)["5h"]; got.Used != "1" || !got.ResetsAt.Equal(until.Add(5*time.Hour)) {
		t.Fatalf("not back on regular schedule: %+v", got)
	}
	var audits int
	if err := f.pool.QueryRow(f.ctx, "SELECT count(*) FROM audit_logs WHERE action=$1", ActionResetTimeAdjust).Scan(&audits); err != nil || audits != 1 {
		t.Fatalf("audits %d %v", audits, err)
	}
}

func TestAdjustResetTimeBatch(t *testing.T) {
	f := newFixture(t)
	u, admin := f.user(identity.RoleUser), f.user(identity.RoleSystemAdmin)
	p := f.plan(PlanInput{Stackable: true, Rules: []Rule{sessionRule("10"), weeklySession("30")}})
	a, _ := f.grant(u.ID, p.ID, 1)
	b, _ := f.grant(u.ID, p.ID, 1)
	idle, _ := f.grant(u.ID, p.ID, 1)
	f.record(a.ID, "m", protocol.Usage{}, "0", f.now)
	f.record(b.ID, "m", protocol.Usage{}, "0", f.now.Add(10*time.Minute))
	f.now = f.now.Add(time.Hour)
	target := Target{Filter: &AudienceFilter{PlanIDs: []uuid.UUID{p.ID}}}
	in := AdjustResetTimeInput{Target: target, Kind: "both", OffsetMinutes: ptr(-60)}
	preview, err := f.svc.AdjustResetTime(f.ctx, admin, in, true, RequestMeta{})
	if err != nil || preview.Affected != 2 || preview.ChangedRules != 4 || preview.Unstarted != 2 {
		t.Fatalf("preview %+v %v", preview, err)
	}
	in.PreviewKey = preview.PreviewKey
	f.record(a.ID, "m", protocol.Usage{}, "0", f.now) // concurrent usage must be preserved
	res, err := f.svc.AdjustResetTime(f.ctx, admin, in, false, RequestMeta{})
	if err != nil || res.Affected != 2 || res.ChangedRules != 4 {
		t.Fatalf("adjust %+v %v", res, err)
	}
	for i, v := range []*SubscriptionView{a, b} {
		got := f.rulesOf(u.ID, v.ID)
		base := v.StartsAt.Add(time.Duration(i) * 10 * time.Minute)
		if !got["5h"].ResetsAt.Equal(base.Add(4*time.Hour)) || !got["weekly"].ResetsAt.Equal(base.Add(167*time.Hour)) || got["weekly"].Used != []string{"2", "1"}[i] {
			t.Fatalf("wrong adjustment: %+v", got)
		}
	}
	if r := f.rulesOf(u.ID, idle.ID)["5h"]; r.ResetsAt != nil || r.WindowStart != nil {
		t.Fatal("unopened session started")
	}
	if _, err := f.svc.AdjustResetTime(f.ctx, admin, in, false, RequestMeta{}); errCode(err) != "reset_preview_changed" {
		t.Fatalf("repeated offset %v", err)
	}
	in = AdjustResetTimeInput{Target: target, Kind: "weekly", ResetAt: &a.EndsAt, IncludeUnstarted: true}
	if r, err := f.svc.AdjustResetTime(f.ctx, admin, in, false, RequestMeta{}); err != nil || r.OutOfRange != 3 || r.Affected != 0 {
		t.Fatalf("expiry %+v %v", r, err)
	}
	early := f.now.Add(10 * time.Minute)
	in.ResetAt = &early
	if r, err := f.svc.AdjustResetTime(f.ctx, admin, in, false, RequestMeta{}); err != nil || r.Affected != 3 {
		t.Fatalf("fixed %+v %v", r, err)
	}
	if r := f.rulesOf(u.ID, idle.ID)["weekly"]; r.Used != "0" || !r.ResetsAt.Equal(early) {
		t.Fatalf("opt-in %+v", r)
	}
	f.now = early.Add(time.Minute)
	f.record(a.ID, "m", protocol.Usage{}, "0", f.now)
	f.record(a.ID, "m", protocol.Usage{}, "0", early.Add(-time.Second)) // late completion
	got := f.rulesOf(u.ID, a.ID)
	if got["weekly"].Used != "1" || !got["weekly"].ResetsAt.Equal(f.now.Add(7*day)) || got["5h"].Used != "4" {
		t.Fatalf("cross-boundary settlement: %+v", got)
	}
}

func TestAdjustResetTimeSelectedSubscriptions(t *testing.T) {
	f := newFixture(t)
	admin := f.user(identity.RoleSystemAdmin)
	week := weeklySession("45")
	week.Meter = MeterCharge
	p := f.plan(PlanInput{Rules: []Rule{week, sessionRule("10")}})
	var subs []*SubscriptionView
	var originals []map[string]RuleUsage
	for range 3 {
		u := f.user(identity.RoleUser)
		sub, _ := f.grant(u.ID, p.ID, 1)
		f.record(sub.ID, "m", protocol.Usage{}, "12.345678901", f.now)
		subs = append(subs, sub)
		originals = append(originals, f.rulesOf(u.ID, sub.ID))
	}
	// Two different users, one duplicate, one subscription left untouched.
	in := AdjustResetTimeInput{
		Target: Target{IDs: []uuid.UUID{subs[0].ID, subs[1].ID, subs[0].ID}},
		Kind:   "weekly", OffsetMinutes: ptr(90),
	}
	res, err := f.svc.AdjustResetTime(f.ctx, admin, in, false, RequestMeta{})
	if err != nil || res.Affected != 2 || res.ChangedRules != 2 {
		t.Fatalf("selected %+v %v", res, err)
	}
	for i, sub := range subs {
		want := originals[i]
		if i < 2 {
			rule := want["weekly"]
			rule.ResetsAt = ptr(rule.ResetsAt.Add(90 * time.Minute))
			want["weekly"] = rule
		}
		got, err := f.svc.Get(f.ctx, sub.ID)
		if err != nil || !got.EndsAt.Equal(sub.EndsAt) || !reflect.DeepEqual(want, f.rulesOf(sub.User.ID, sub.ID)) {
			t.Fatalf("subscription %d changed unexpectedly: %+v %v", i, got, err)
		}
	}
}

func TestAdjustedSessionSurvivesCleanup(t *testing.T) {
	f := newFixture(t)
	u, admin := f.user(identity.RoleUser), f.user(identity.RoleSystemAdmin)
	p := f.plan(PlanInput{Duration: "60d", Rules: []Rule{weeklySession("10")}})
	sub, _ := f.grant(u.ID, p.ID, 1)
	f.record(sub.ID, "m", protocol.Usage{}, "0", f.now)
	next := f.now.Add(40 * day)
	in := AdjustResetTimeInput{Target: Target{IDs: []uuid.UUID{sub.ID}}, Kind: "weekly", ResetAt: &next}
	if _, err := f.svc.AdjustResetTime(f.ctx, admin, in, false, RequestMeta{}); err != nil {
		t.Fatal(err)
	}
	f.now = f.now.Add(35 * day)
	if _, err := f.svc.Sweep(f.ctx, f.now); err != nil {
		t.Fatal(err)
	}
	if r := f.rulesOf(u.ID, sub.ID)["weekly"]; r.Used != "1" || !r.ResetsAt.Equal(next) {
		t.Fatalf("swept active window %+v", r)
	}
}
