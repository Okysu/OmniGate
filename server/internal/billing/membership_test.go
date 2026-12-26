package billing

import (
	"log/slog"
	"sync"

	"testing"
	"time"

	"github.com/google/uuid"

	"omnigate/internal/audit"
	"omnigate/internal/identity"
	"omnigate/internal/money"
	"omnigate/internal/subscription"
)

func TestMembershipMonthBoundaries(t *testing.T) {
	c := defaultMembership()
	c.Started = time.Date(2026, 12, 28, 1, 0, 0, 0, membershipZone)
	at := func(m int) time.Time { return time.Date(2027, time.Month(m), 1, 0, 0, 0, 0, membershipZone).UTC() }
	history := []growthEvent{{At: c.Started.Add(-time.Second), amount: yuan(200)}}
	check := func(now time.Time, want int, balance, month string) {
		t.Helper()
		m := c.project(history, now)
		if m.Level != want || m.Peak != 4 || m.Balance != balance || m.Assessment != month {
			t.Fatalf("%s: %+v", now, m)
		}
	}
	check(at(2), 4, "0", "2027-02")
	check(at(3).Add(-time.Nanosecond), 4, "0", "2027-02")
	history = append(history, growthEvent{At: at(2), amount: yuan(30)})
	check(at(3), 3, "0", "2027-03")
	check(at(4), 2, "0", "2027-04")
	history = append(history, growthEvent{At: at(4), amount: yuan(25)}, growthEvent{At: at(4).Add(time.Hour), amount: yuan(25)})
	check(at(4).Add(time.Hour), 4, "50", "2027-04")
	check(at(5), 4, "0", "2027-05")
	check(at(6), 3, "0", "2027-06")
	history = []growthEvent{{At: c.Started, amount: yuan(240)}}
	check(at(2), 4, "200", "2027-02")
	check(at(6), 4, "0", "2027-06")
	check(at(7), 3, "0", "2027-07")
	split := c.project([]growthEvent{{At: c.Started, amount: yuan(30)}, {At: c.Started.Add(time.Minute), amount: yuan(20)}}, at(1))
	if split.Level != 2 || split.Balance != "40" {
		t.Fatal(split)
	}
}
func TestMembershipSourcesAndClaims(t *testing.T) {
	f := newFixture(t)
	h := newHTTP(t, f)
	user, peer, admin := f.user(identity.RoleUser), f.user(identity.RoleUser), f.user(identity.RoleSystemAdmin)
	const path = "/api/admin/billing/membership"
	call := func(method, endpoint string, body any) map[string]any {
		t.Helper()
		status, v := h.do(admin, identity.RoleSystemAdmin, method, endpoint, body)
		if status != 200 {
			t.Fatalf("%s %d %v", endpoint, status, v)
		}
		return v
	}
	if code, _ := h.do(user, identity.RoleUser, "GET", path, nil); code != 403 {
		t.Fatalf("unexpected role access %d", code)
	}
	if v := call("GET", path, nil); len(v["members"].([]any)) != 3 {
		t.Fatal(v)
	}
	if v := call("GET", "/api/billing/membership", nil); v["enabled"] != false {
		t.Fatal(v)
	}
	_, e := f.pool.Exec(f.ctx, "INSERT INTO workspace_links(workspace_id,person_id) VALUES($1,$1),($2,$1)", user.ID, peer.ID)
	if e != nil {
		t.Fatal(e)
	}
	batch, codes := f.batch(BatchInput{Amount: amt("30"), Count: 1})
	if _, e = f.svc.Redeem(f.ctx, peer, codes[0], RequestMeta{}); e != nil {
		t.Fatal(e)
	}
	_, entry, e := f.svc.AdjustWallet(f.ctx, admin, user.ID, AdjustInput{Amount: amt("20"), Version: 1, Note: "cash"}, RequestMeta{})
	if e != nil {
		t.Fatal(e)
	}
	c := defaultMembership()
	c.Enabled = true
	c.Levels[2].Draws = 2
	input := memberImport{Config: c, Batches: map[uuid.UUID]string{batch.ID: "999"}, Manual: []uuid.UUID{entry.ID}}
	v := call("POST", path+"/preview", input)
	if v["members"].([]any)[0].(map[string]any)["state"].(map[string]any)["growth"] != "50" {
		t.Fatal(v)
	}
	if events, e := memberEvents(f.ctx, f.pool, user.ID); e != nil || len(events) != 0 {
		t.Fatal(events, e)
	}
	call("PUT", path, input)
	if code, _ := h.do(admin, identity.RoleSystemAdmin, "PUT", path, input); code != 409 {
		t.Fatalf("stale save %d", code)
	}
	if v := call("GET", path, nil); len(v["members"].([]any)) != 3 {
		t.Fatal(v)
	}
	get := func(a Actor) map[string]any {
		status, v := h.do(a, identity.RoleUser, "GET", "/api/billing/membership", nil)
		if status != 200 {
			t.Fatal(v)
		}
		return v["state"].(map[string]any)
	}
	if m := get(peer); m["growth"] != "50" || m["balance"] != "0" {
		t.Fatal(m)
	}
	_, codes = f.batch(BatchInput{Amount: amt("10"), Count: 1, Growth: true})
	if _, e = f.svc.Redeem(f.ctx, user, codes[0], RequestMeta{}); e != nil {
		t.Fatal(e)
	}
	if m := get(peer); m["growth"] != "60" || m["balance"] != "10" || m["chances"] != float64(2) {
		t.Fatal(m)
	}
	var wg sync.WaitGroup
	results := make(chan int, 2)
	for _, a := range []Actor{user, peer} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			code, _ := h.do(a, identity.RoleUser, "POST", "/api/billing/membership/draw", nil)
			results <- code
		}()
	}
	wg.Wait()
	close(results)
	success := 0
	for code := range results {
		if code == 200 {
			success++
		} else if code != 409 {
			t.Errorf("unexpected claim status %d", code)
		}
	}
	if success != 1 {
		t.Fatal(success)
	}
	if m := get(user); m["chances"] != float64(0) {
		t.Fatal(m)
	}
	before := f.wallet(user.ID)
	reverse := map[string]any{"id": entry.ID, "note": "已退款"}
	call("POST", path+"/reverse", reverse)
	if code, _ := h.do(admin, identity.RoleSystemAdmin, "POST", path+"/reverse", reverse); code != 409 {
		t.Fatalf("duplicate refund %d", code)
	}
	if m := get(user); m["growth"] != "40" || m["balance"] != "0" {
		t.Fatal(m)
	}
	if f.wallet(user.ID).Balance != before.Balance {
		t.Fatal("growth correction mutated wallet")
	}
}
func TestMembershipPlanAndManualSources(t *testing.T) {
	f := newFixture(t)
	admin, u := f.user(identity.RoleSystemAdmin), f.user(identity.RoleUser)
	log := slog.New(slog.DiscardHandler)
	subs := subscription.NewService(f.pool, audit.NewRecorder(f.pool, log), log)
	p, err := subs.CreatePlan(f.ctx, subscription.Actor{ID: admin.ID, Name: admin.Name}, subscription.PlanInput{Name: "P", Duration: "30d", Rules: []subscription.Rule{{ID: "n", Meter: subscription.MeterRequests, Limit: "10", Window: subscription.Window{Kind: subscription.WindowLifetime}}}}, subscription.RequestMeta{})
	if err != nil {
		t.Fatal(err)
	}
	for _, paid := range []string{"", "19.5"} {
		_, codes := f.batch(BatchInput{Kind: BatchKindPlan, PlanID: &p.ID, Periods: 1, Count: 1, Growth: paid != "", GrowthAmount: paid})
		if _, err = f.svc.Redeem(f.ctx, u, codes[0], RequestMeta{}); err != nil {
			t.Fatal(err)
		}
	}
	w, _, err := f.svc.AdjustWallet(f.ctx, admin, u.ID, AdjustInput{Amount: amt("30.5"), Version: 1, Note: "cash", Growth: true}, RequestMeta{})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err = f.svc.AdjustWallet(f.ctx, admin, u.ID, AdjustInput{Amount: -yuan(1), Version: w.Version, Note: "invalid", Growth: true}, RequestMeta{}); err == nil || f.wallet(u.ID).Balance != w.Balance {
		t.Fatal("invalid recharge was not rolled back")
	}
	c := defaultMembership()
	c.Enabled = true
	h := newHTTP(t, f)
	if status, v := h.do(admin, identity.RoleSystemAdmin, "PUT", "/api/admin/billing/membership", memberImport{Config: c}); status != 200 {
		t.Fatal(status, v)
	}
	if pct, e := f.svc.MemberWallet(f.ctx, u.ID, f.svc.now()); e != nil || pct != 98 {
		t.Fatal(pct, e)
	}
	if _, err = f.pool.Exec(f.ctx, "UPDATE user_groups SET price_multiplier_nano=900000000 WHERE is_default"); err != nil {
		t.Fatal(err)
	}
	if pct, e := f.svc.MemberWallet(f.ctx, u.ID, f.svc.now()); e != nil || pct != 100 {
		t.Fatal(pct, e)
	}
}
func TestMembershipRateValidation(t *testing.T) {
	c := defaultMembership()
	c.Levels[2].Rates = []MemberRate{{Group: "test", New: 95, Renew: 97, Upgrade: 98}}
	if err := c.validate(); err != nil {
		t.Fatal(err)
	}
	for k, want := range map[string]money.Amount{"new": amt("9.5"), "renew": amt("9.7"), "upgrade": amt("9.8")} {
		if v := c.Levels[2].price("test", k, yuan(10)); v != want {
			t.Fatal(v)
		}
	}
	c.Levels[2].Rates = append(c.Levels[2].Rates, c.Levels[2].Rates[0])
	if c.validate() == nil {
		t.Fatal("duplicate group accepted")
	}
}
