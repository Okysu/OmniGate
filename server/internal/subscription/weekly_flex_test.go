package subscription

import (
	"context"
	"net/http"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"omnigate/internal/identity"
	"omnigate/internal/money"
	"omnigate/internal/platform/db"
	"omnigate/internal/protocol"
)

func flexPlan() PlanInput {
	return PlanInput{AllowWeeklyFlex: true, ListPrice: ptr(money.MustParse("49")), Duration: "30d", Models: []string{"m", "weighted"},
		Rules: []Rule{{ID: "week", Meter: MeterCharge, Limit: "80", ModelWeights: map[string]string{"weighted": "1.2"}, Window: Window{Kind: WindowSession, Duration: "7d"}}}}
}

func newFlexFixture(t *testing.T) (*fixture, Actor, uuid.UUID, WeeklyFlexInput) {
	t.Helper()
	return flexFixtureWithUsage(t, "80.01")
}

func flexFixtureWithUsage(t *testing.T, charge string) (*fixture, Actor, uuid.UUID, WeeklyFlexInput) {
	t.Helper()
	f := newFixture(t)
	u := f.user(identity.RoleUser)
	v, _ := f.grant(u.ID, f.plan(flexPlan()).ID, 2)
	f.svc.PaidThrough = func(context.Context, db.Querier, uuid.UUID, time.Time) (time.Time, error) { return v.EndsAt, nil }
	in := WeeklyFlexInput{WeeklyFlexTerms: WeeklyFlexTerms{BPS: 2000, CooldownDays: 30, TriggerBPS: 8000},
		RuleID: "week", Start: f.now, Reset: f.now.Add(7 * day), Limit: "80"}
	f.record(v.ID, "m", protocol.Usage{}, charge, f.now)
	f.now = f.now.Add(time.Minute)
	return f, u, v.ID, in
}

func TestWeeklyFlexEarlyActivation(t *testing.T) {
	f, u, id, in := flexFixtureWithUsage(t, "63.999999999")
	h := newHTTP(t, f)
	activate := func(body WeeklyFlexInput, want int) {
		t.Helper()
		path := "/api/billing/subscriptions/" + id.String() + "/weekly-flex"
		if st, res := h.do(u, identity.RoleUser, "POST", path, body); st != want {
			t.Fatalf("activation: got %d want %d: %v", st, want, res)
		}
	}
	rule := func() RuleUsage { return f.mine(u.ID)[0].Rules[0] }
	if w := rule().WeeklyFlex; w == nil || w.Status != "standby" || w.TriggerBPS != 8000 {
		t.Fatalf("below threshold: %+v", w)
	}
	activate(in, 409)
	f.record(id, "m", protocol.Usage{}, "0.000000001", f.now)
	if r := rule(); r.Exceeded || r.Remaining != "16" || r.WeeklyFlex == nil || r.WeeklyFlex.Status != "available" {
		t.Fatalf("at threshold: %+v", r)
	}
	admitted(t, f.decide(u.ID, "m", f.now), id)
	other := in
	other.TriggerBPS = 0
	activate(other, 409)
	activate(in, 200)
	check := func(used, left, spent, next string) {
		t.Helper()
		r := rule()
		w := r.WeeklyFlex
		if r.Exceeded || r.Limit != "96" || r.Used != used || r.Remaining != left || !r.ResetsAt.Equal(in.Reset) ||
			w == nil || w.Status != "active" || w.Spent != spent || w.NextLimit != next {
			t.Fatalf("unexpected settlement: %+v %+v", r, w)
		}
	}
	check("64", "32", "0", "80")
	f.record(id, "m", protocol.Usage{}, "10", f.now)
	check("74", "22", "0", "80")
	// A single request spans the last 6 ordinary units and 5 advanced units.
	f.record(id, "m", protocol.Usage{}, "11", f.now)
	check("85", "11", "5", "75")
	f.now = in.Reset
	if r := rule(); r.Limit != "75" || r.Remaining != "75" || r.WeeklyFlex.Status != "deducted" {
		t.Fatalf("next window: %+v", r)
	}
}

func TestWeeklyFlexRechecksTriggerBeforeActivation(t *testing.T) {
	f, u, id, in := flexFixtureWithUsage(t, "64")
	admin := f.user(identity.RoleSystemAdmin)
	planID := f.mine(u.ID)[0].Plan.ID
	edit := func(version, trigger int, status string) {
		t.Helper()
		if _, err := f.svc.UpdatePlan(f.ctx, admin, planID, PlanPatch{Version: version, WeeklyFlexTriggerBPS: &trigger}, RequestMeta{}); err != nil {
			t.Fatal(err)
		}
		if w := f.mine(u.ID)[0].Rules[0].WeeklyFlex; w == nil || w.TriggerBPS != trigger || w.Status != status {
			t.Fatalf("edited threshold: %+v", w)
		}
	}
	reject := func() {
		t.Helper()
		if _, err := f.svc.ActivateWeeklyFlex(f.ctx, u, id, in, RequestMeta{}); errCode(err) != "weekly_flex_unavailable" {
			t.Fatalf("stale activation: %v", err)
		}
	}
	edit(1, 10000, "standby")
	in.TriggerBPS = 10000
	reject()
	edit(2, 7525, "available")
	in.TriggerBPS = 8000 // Usage meets both thresholds, but the dialog is stale.
	reject()
	in.TriggerBPS = 7525
	remaining := "20" // Now at 75%, just below the new threshold.
	_, err := f.svc.AdjustQuota(f.ctx, admin, AdjustQuotaInput{Target: Target{IDs: []uuid.UUID{id}}, RuleID: "week", Remaining: &remaining}, false, RequestMeta{})
	if err != nil {
		t.Fatal(err)
	}
	reject()
	f.record(id, "m", protocol.Usage{}, "0.2", f.now)
	if _, err := f.svc.ActivateWeeklyFlex(f.ctx, u, id, in, RequestMeta{}); err != nil {
		t.Fatal(err)
	}
}

func TestWeeklyFlexAdmissionAndSettlement(t *testing.T) {
	f, u, id, in := newFlexFixture(t)
	h := newHTTP(t, f)
	path := "/api/billing/subscriptions/" + id.String() + "/weekly-flex"
	activate := func(a Actor, body WeeklyFlexInput, want int) {
		t.Helper()
		if got, res := h.do(a, identity.RoleUser, http.MethodPost, path, body); got != want {
			t.Fatalf("activate: %d want %d: %v", got, want, res)
		}
	}
	rule := func() RuleUsage { return f.mine(u.ID)[0].Rules[0] }
	if v := rule(); v.WeeklyFlex == nil || v.WeeklyFlex.Status != "available" || v.WeeklyFlex.NextLimit != "64" {
		t.Fatalf("offer %+v", v)
	}
	activate(f.user(identity.RoleUser), in, 404)
	bad := in
	bad.Reset = bad.Reset.Add(time.Second)
	activate(u, bad, 409)
	bad = in
	bad.Limit = "800"
	activate(u, bad, 409)
	activate(u, in, 200)
	activate(u, in, 409)
	if v := rule(); v.Limit != "96" || v.Remaining != "16" || v.Exceeded || !v.ResetsAt.Equal(in.Reset) {
		t.Fatalf("activated %+v", v)
	}
	admitted(t, f.decide(u.ID, "m", f.now), id)
	// The gateway can settle older in-flight requests after activation.
	f.record(id, "m", protocol.Usage{}, "1", in.Start.Add(5*time.Second))
	for i := 0; i < 2; i++ {
		if err := f.svc.Record(f.ctx, id, "replay", "weighted", protocol.Usage{}, money.MustParse("10"), f.now); err != nil {
			t.Fatal(err)
		}
	}
	if v := rule(); v.Remaining != "4" || v.WeeklyFlex.Spent != "12" || v.WeeklyFlex.NextLimit != "68" {
		t.Fatalf("draw %+v", v)
	}
	f.now = in.Reset
	if v := rule(); v.Limit != "68" || v.Remaining != "68" || v.WindowStart != nil || v.WeeklyFlex.Status != "deducted" {
		t.Fatalf("pending %+v", v)
	}
	f.now = f.now.Add(9 * day)
	f.record(id, "m", protocol.Usage{}, "68", f.now)
	if v := rule(); v.Limit != "68" || !v.Exceeded || !v.ResetsAt.Equal(f.now.Add(7*day)) {
		t.Fatalf("next %+v", v)
	}
	if d := f.decide(u.ID, "m", f.now); d.SubscriptionID != nil {
		t.Fatal("deducted limit not enforced")
	}
	f.now = f.now.Add(7 * day)
	if v := rule(); v.Limit != "80" || v.Remaining != "80" || v.WeeklyFlex != nil {
		t.Fatalf("charged twice %+v", v)
	}
	f.record(id, "m", protocol.Usage{}, "80", f.now)
	if v := rule(); v.WeeklyFlex == nil || v.WeeklyFlex.Status != "cooldown" {
		t.Fatalf("cooldown %+v", v)
	}
	f.now = f.now.Add(8 * day)
	f.record(id, "m", protocol.Usage{}, "80", f.now)
	if v := rule(); v.WeeklyFlex == nil || v.WeeklyFlex.Status != "available" {
		t.Fatalf("after cooldown %+v", v)
	}
}

func TestWeeklyFlexPaidAndSupply(t *testing.T) {
	f, u, id, in := newFlexFixture(t)
	check := func() {
		t.Helper()
		if _, err := f.svc.ActivateWeeklyFlex(f.ctx, u, id, in, RequestMeta{}); errCode(err) != "weekly_flex_unavailable" {
			t.Fatalf("expected rejected activation, got %v", err)
		}
	}
	paid := f.svc.PaidThrough
	f.svc.PaidThrough = nil
	check()
	f.svc.PaidThrough = func(context.Context, db.Querier, uuid.UUID, time.Time) (time.Time, error) { return in.Reset, nil }
	check()
	f.svc.PaidThrough = paid
	f.svc.CheckFlexSupply = func(context.Context, db.Querier, []string, time.Time) (bool, error) { return false, nil }
	check()
	if v := f.mine(u.ID)[0].Rules[0].WeeklyFlex; v == nil || v.Status != "paused" {
		t.Fatalf("supply %+v", v)
	}
	f.svc.CheckFlexSupply = nil
	if _, err := f.pool.Exec(f.ctx, "UPDATE subscriptions SET ends_at=$2 WHERE id=$1", id, in.Reset); err != nil {
		t.Fatal(err)
	}
	check()
}

func TestWeeklyFlexConcurrentAndReset(t *testing.T) {
	f, u, id, in := newFlexFixture(t)
	other := flexPlan()
	other.Name = "Second"
	s, _ := f.grant(u.ID, f.plan(other).ID, 1)
	f.record(s.ID, "m", protocol.Usage{}, "80", in.Start)
	var wg sync.WaitGroup
	results := make(chan uuid.UUID, 2)
	for _, sid := range []uuid.UUID{id, s.ID} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := f.svc.ActivateWeeklyFlex(f.ctx, u, sid, in, RequestMeta{}); err == nil {
				results <- sid
			} else if errCode(err) != "weekly_flex_unavailable" {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	close(results)
	if len(results) != 1 {
		t.Fatalf("%d activations", len(results))
	}
	id = <-results
	for i := 0; i < 5; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if err := f.svc.Record(f.ctx, id, uuid.NewString(), "m", protocol.Usage{}, money.MustParse("5"), f.now); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	check := func(limit, left, spent string) {
		t.Helper()
		v, err := f.svc.Get(f.ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		r := v.Rules[0]
		if r.Limit != limit || r.Remaining != left || r.WeeklyFlex == nil || r.WeeklyFlex.Spent != spent {
			t.Fatalf("%+v", r)
		}
	}
	check("96", "0", "16")
	reset := func() {
		if _, err := f.svc.ResetQuota(f.ctx, f.user(identity.RoleSystemAdmin), ResetInput{Target: Target{IDs: []uuid.UUID{id}}}, false, RequestMeta{}); err != nil {
			t.Fatal(err)
		}
	}
	reset()
	check("96", "80", "16")
	f.now = in.Reset
	f.record(id, "m", protocol.Usage{}, "1", f.now)
	check("64", "63", "16")
	reset()
	check("64", "64", "16")
}

func TestWeeklyFlexRejectIncompatiblePlans(t *testing.T) {
	for _, change := range []func(*PlanInput){
		func(p *PlanInput) { p.Stackable = true },
		func(p *PlanInput) { p.Hidden = true },
		func(p *PlanInput) { p.Rules[0].Window.Duration = "5h" },
		func(p *PlanInput) { p.Rules[0].Meter = MeterRequests },
		func(p *PlanInput) { p.Rules[0].Models = []string{"m"} },
		func(p *PlanInput) { p.Rules = append(p.Rules, sessionRule("1")) },
		func(p *PlanInput) {
			p.Rules[0].Window = Window{Kind: WindowFlow, Initial: "1", Every: "30d", PerHour: "1"}
		},
	} {
		p := flexPlan()
		p.Name = "test"
		change(&p)
		if validatePlan(&p) == nil {
			t.Fatal("enabled incompatible plan")
		}
	}
}

func TestWeeklyFlexCardAndAdjustments(t *testing.T) {
	f, u, id, in := newFlexFixture(t)
	admin := f.user(identity.RoleSystemAdmin)
	if _, err := f.svc.ActivateWeeklyFlex(f.ctx, u, id, in, RequestMeta{}); err != nil {
		t.Fatal(err)
	}
	f.record(id, "m", protocol.Usage{}, "6", f.now)
	target := Target{IDs: []uuid.UUID{id}}
	adjust := func(left string) error {
		_, err := f.svc.AdjustQuota(f.ctx, admin, AdjustQuotaInput{Target: target, RuleID: "week", Remaining: &left}, false, RequestMeta{})
		return err
	}
	check := func(limit, left string) {
		t.Helper()
		v := f.rulesOf(u.ID, id)["week"]
		if v.Limit != limit || v.Remaining != left || v.WeeklyFlex == nil || v.WeeklyFlex.Spent != "6" {
			t.Fatalf("unexpected balance %+v", v)
		}
	}
	if adjust("5") == nil || adjust("91") == nil {
		t.Fatal("can change the advance by editing ordinary remaining")
	}
	if err := adjust("25"); err != nil {
		t.Fatal(err)
	}
	check("96", "25")
	card := f.myCards(u.ID, f.issue(IssueCardsInput{Kind: CardKindWeekly, Target: usersTarget(u.ID)}).Batch.ID)[0]
	if _, err := f.svc.UseCard(f.ctx, u, card.ID, id, RequestMeta{}); err != nil {
		t.Fatal(err)
	}
	check("96", "90")
	f.record(id, "m", protocol.Usage{}, "2", f.now)
	check("96", "88")
	f.now = in.Reset
	reset := f.now.Add(time.Hour)
	if _, err := f.svc.AdjustResetTime(f.ctx, admin, AdjustResetTimeInput{Target: target, Kind: CardKindWeekly, IncludeUnstarted: true, ResetAt: &reset}, false, RequestMeta{}); err != nil {
		t.Fatal(err)
	}
	check("74", "74")
	if err := adjust("48"); err != nil {
		t.Fatal(err)
	}
	check("74", "48")
	f.now = reset
	if r := f.rulesOf(u.ID, id)["week"]; r.Limit != "80" || r.WeeklyFlex != nil {
		t.Fatalf("charged again after edited reset %+v", r)
	}
}

func TestWeeklyFlexLinkedWorkspacesAndDisable(t *testing.T) {
	f, u, id, in := newFlexFixture(t)
	peer := f.user(identity.RoleUser)
	if _, err := f.pool.Exec(f.ctx, "INSERT INTO workspace_links(workspace_id,person_id) VALUES($1,$1),($2,$1)", u.ID, peer.ID); err != nil {
		t.Fatal(err)
	}
	other, _ := f.grant(peer.ID, f.plan(flexPlan()).ID, 1)
	f.record(other.ID, "m", protocol.Usage{}, "80", in.Start)
	v, err := f.svc.ActivateWeeklyFlex(f.ctx, u, id, in, RequestMeta{})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.svc.ActivateWeeklyFlex(f.ctx, peer, other.ID, in, RequestMeta{}); errCode(err) != "weekly_flex_unavailable" {
		t.Fatalf("linked user gained second activation: %v", err)
	}
	if _, err = f.svc.UpdatePlan(f.ctx, f.user(identity.RoleSystemAdmin), v.Plan.ID, PlanPatch{Version: 1, AllowWeeklyFlex: ptr(false)}, RequestMeta{}); err != nil {
		t.Fatal(err)
	}
	f.record(id, "m", protocol.Usage{}, "1", f.now)
	r := f.rulesOf(u.ID, id)["week"]
	if r.Remaining != "15" || r.WeeklyFlex == nil || r.WeeklyFlex.Spent != "1" {
		t.Fatalf("disabling revoked the active transfer %+v", r)
	}
	sub, err := getSub(f.ctx, f.pool, id, false)
	if err != nil {
		t.Fatal(err)
	}
	bad := &Plan{ID: uuid.New(), ListPrice: ptr(money.MustParse("90")), Duration: "30d", Rules: []Rule{sessionRule("1")}}
	if _, err = UpgradeCheck(sub, nil, bad, nil, f.now); err == nil {
		t.Fatal("upgrade would discard carried usage")
	}
	f.now = in.Reset
	if r = f.rulesOf(u.ID, id)["week"]; r.Limit != "79" {
		t.Fatalf("transfer lost %+v", r)
	}
}

func TestWeeklyFlexUnusedDoesNotReduceNextWindow(t *testing.T) {
	f, u, id, in := newFlexFixture(t)
	if _, err := f.svc.ActivateWeeklyFlex(f.ctx, u, id, in, RequestMeta{}); err != nil {
		t.Fatal(err)
	}
	f.now = in.Reset
	f.record(id, "m", protocol.Usage{}, "7", f.now)
	if r := f.rulesOf(u.ID, id)["week"]; r.Limit != "80" || r.Remaining != "73" {
		t.Fatalf("unused portion charged %+v", r)
	}
}

func TestWeeklyFlexPlanTermsHTTP(t *testing.T) {
	f := newFixture(t)
	h := newHTTP(t, f)
	admin := f.user(identity.RoleSystemAdmin)
	const path = "/api/admin/billing/plans"
	create := func(name string, custom bool) string {
		t.Helper()
		p := flexPlan()
		body := map[string]any{"name": name, "duration": p.Duration, "models": p.Models, "rules": p.Rules, "allowWeeklyFlex": true}
		bps, days, trigger := 2000, 30, 8000
		if custom {
			bps, days, trigger = 2027, 15, 8525
			body["weeklyFlexBps"], body["weeklyFlexCooldownDays"], body["weeklyFlexTriggerBps"] = bps, days, trigger
		}
		st, got := h.do(admin, identity.RoleSystemAdmin, "POST", path, body)
		if st != 201 || got["weeklyFlexBps"] != float64(bps) || got["weeklyFlexCooldownDays"] != float64(days) || got["weeklyFlexTriggerBps"] != float64(trigger) {
			t.Fatalf("create: %d %v", st, got)
		}
		return got["id"].(string)
	}
	original := create("default", false)
	id := create("custom", true)
	for field, invalid := range map[string][]int{"weeklyFlexBps": {-1, 0, 10000}, "weeklyFlexCooldownDays": {-1, 0, 367}, "weeklyFlexTriggerBps": {-1, 0, 10001}} {
		for _, bad := range invalid {
			st, got := h.do(admin, identity.RoleSystemAdmin, "PATCH", path+"/"+id, map[string]any{"version": 1, field: bad})
			if _, details := errOf(got); st != 422 || details[field] == nil {
				t.Fatalf("accepted %s=%d: %d %v", field, bad, st, got)
			}
		}
	}
	patch := func(body map[string]any, bps, days, trigger int) {
		t.Helper()
		st, got := h.do(admin, identity.RoleSystemAdmin, "PATCH", path+"/"+id, body)
		if st != 200 || got["weeklyFlexBps"] != float64(bps) || got["weeklyFlexCooldownDays"] != float64(days) || got["weeklyFlexTriggerBps"] != float64(trigger) {
			t.Fatalf("patch: %d %v", st, got)
		}
	}
	patch(map[string]any{"version": 1, "weeklyFlexBps": 1}, 1, 15, 8525)
	patch(map[string]any{"version": 2, "weeklyFlexCooldownDays": 366}, 1, 366, 8525)
	patch(map[string]any{"version": 3, "weeklyFlexBps": 9999, "weeklyFlexCooldownDays": 1}, 9999, 1, 8525)
	patch(map[string]any{"version": 4, "allowWeeklyFlex": false}, 9999, 1, 8525)
	patch(map[string]any{"version": 5, "allowWeeklyFlex": true}, 9999, 1, 8525)
	patch(map[string]any{"version": 6, "weeklyFlexTriggerBps": 1}, 9999, 1, 1)
	patch(map[string]any{"version": 7, "weeklyFlexTriggerBps": 10000}, 9999, 1, 10000)
	p, err := f.svc.GetPlan(f.ctx, uuid.MustParse(original))
	if err != nil || p.WeeklyFlexBPS != 2000 || p.WeeklyFlexCooldownDays != 30 || p.WeeklyFlexTriggerBPS != 8000 {
		t.Fatalf("other plan changed: %+v %v", p, err)
	}
}

func TestWeeklyFlexTermsPinnedAcrossPlans(t *testing.T) {
	f, u, id, in := newFlexFixture(t)
	admin := f.user(identity.RoleSystemAdmin)
	planID := f.mine(u.ID)[0].Plan.ID
	change := func(version, bps, days, trigger int) {
		t.Helper()
		_, err := f.svc.UpdatePlan(f.ctx, admin, planID, PlanPatch{
			Version: version, WeeklyFlexBPS: &bps, WeeklyFlexCooldownDays: &days, WeeklyFlexTriggerBPS: &trigger,
		}, RequestMeta{})
		if err != nil {
			t.Fatal(err)
		}
	}
	// Terms also apply to existing paid subscriptions that have not activated yet.
	change(1, 2027, 4, 9200)
	r := f.mine(u.ID)[0].Rules[0]
	want := WeeklyFlexTerms{BPS: 2027, CooldownDays: 4, TriggerBPS: 9200}
	if w := r.WeeklyFlex; w == nil || w.WeeklyFlexTerms != want || w.Cap != "16.216" || w.NextLimit != "63.784" {
		t.Fatalf("unexpected edited offer: %+v", w)
	}
	for _, stale := range []WeeklyFlexTerms{{}, {BPS: 2000, CooldownDays: 4}, {BPS: 2027, CooldownDays: 30}, {BPS: 2027, CooldownDays: 4, TriggerBPS: 8000}} {
		in.WeeklyFlexTerms = stale
		if _, err := f.svc.ActivateWeeklyFlex(f.ctx, u, id, in, RequestMeta{}); errCode(err) != "weekly_flex_unavailable" {
			t.Fatalf("stale confirmation %+v: %v", stale, err)
		}
	}
	in.WeeklyFlexTerms = want
	until := f.now.Add(4 * day)
	if _, err := f.svc.ActivateWeeklyFlex(f.ctx, u, id, in, RequestMeta{}); err != nil {
		t.Fatal(err)
	}
	change(2, 1000, 1, 10000)
	f.record(id, "m", protocol.Usage{}, "10", f.now)
	r = f.mine(u.ID)[0].Rules[0]
	if w := r.WeeklyFlex; w == nil || w.WeeklyFlexTerms != want || w.Cap != "16.216" || w.Spent != "10" || w.NextLimit != "70" || w.AvailableAt == nil || !w.AvailableAt.Equal(until) {
		t.Fatalf("activation changed after edit: %+v", w)
	}
	other := flexPlan()
	other.Name, other.WeeklyFlexBPS, other.WeeklyFlexCooldownDays = "other", ptr(3000), ptr(2)
	s, _ := f.grant(u.ID, f.plan(other).ID, 1)
	second := WeeklyFlexInput{WeeklyFlexTerms: WeeklyFlexTerms{BPS: 3000, CooldownDays: 2, TriggerBPS: 8000}, RuleID: "week", Start: f.now, Reset: f.now.Add(7 * day), Limit: "80"}
	f.record(s.ID, "m", protocol.Usage{}, "80", f.now)
	f.now = until.Add(-time.Second)
	if _, err := f.svc.ActivateWeeklyFlex(f.ctx, u, s.ID, second, RequestMeta{}); errCode(err) != "weekly_flex_unavailable" {
		t.Fatalf("second plan shortened the first cooldown: %v", err)
	}
	for _, v := range f.mine(u.ID) {
		if v.ID == s.ID {
			w := v.Rules[0].WeeklyFlex
			if w == nil || w.Status != "cooldown" || w.Cap != "24" || w.AvailableAt == nil || !w.AvailableAt.Equal(until) {
				t.Fatalf("unexpected cooldown on other plan: %+v", w)
			}
		}
	}
	f.now = until
	v, err := f.svc.ActivateWeeklyFlex(f.ctx, u, s.ID, second, RequestMeta{})
	if err != nil {
		t.Fatal(err)
	}
	if w := v.Rules[0].WeeklyFlex; w == nil || w.Cap != "24" || w.AvailableAt == nil || !w.AvailableAt.Equal(until.Add(2*day)) {
		t.Fatalf("second plan terms not applied: %+v", w)
	}
	f.now = in.Reset
	if r := f.rulesOf(u.ID, id)["week"]; r.Limit != "70" {
		t.Fatalf("changed terms affected settlement %+v", r)
	}
}

func TestWeeklyFlexLegacySnapshot(t *testing.T) {
	var state flexState
	err := state.decode(`{"ruleId":"week","activatedAt":"2026-12-01T01:00:00Z","start":"2026-12-01T00:00:00Z","cap":"16","spent":"3"}`)
	if err != nil || state.BPS != 2000 || state.CooldownDays != 30 || state.TriggerBPS != 10000 || !state.availableAt().Equal(state.ActivatedAt.Add(30*day)) {
		t.Fatalf("legacy advance: %+v %v", state, err)
	}
	f, u, id, in := newFlexFixture(t)
	in.WeeklyFlexTerms = WeeklyFlexTerms{}
	if _, err := f.svc.ActivateWeeklyFlex(f.ctx, u, id, in, RequestMeta{}); err != nil {
		t.Fatalf("legacy client at exhaustion: %v", err)
	}
}
