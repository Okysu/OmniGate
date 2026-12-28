package billing

import (
	"encoding/json"
	"log/slog"
	"testing"
	"time"

	"github.com/google/uuid"

	"omnigate/internal/audit"
	"omnigate/internal/identity"
	"omnigate/internal/subscription"
)

// Exercise the same user-facing options and payment transaction as the store.
func TestPurchaseRequirements(t *testing.T) {
	f := newFixture(t)
	admin, user, other := f.user(identity.RoleSystemAdmin), f.user(identity.RoleUser), f.user(identity.RoleUser)
	a := subscription.Actor{ID: admin.ID, Name: admin.Name}
	svc := subscription.NewService(f.pool, audit.NewRecorder(f.pool, slog.Default()), slog.Default())
	f.credit(user.ID, "3000")
	now := time.Now().UTC().Add(time.Minute).Truncate(time.Second)
	f.svc.now = func() time.Time { return now }
	makePlan := func(name, price string, pack bool, req subscription.PurchaseRequirement) *subscription.Plan {
		t.Helper()
		stock := int64(25)
		in := subscription.PlanInput{
			Name: name, ListPrice: ptrAmount(price), Stock: &stock, Duration: "30d", Group: "GPT",
			Models: []string{"sol", "astra"}, PurchaseRequirement: req, Stackable: pack,
			Rules: []subscription.Rule{{ID: "total", Meter: subscription.MeterCharge, Limit: "10", Window: subscription.Window{Kind: subscription.WindowLifetime}}},
		}
		if pack {
			in.Duration, in.Group = "7d", "packs"
		}
		p, err := svc.CreatePlan(f.ctx, a, in, subscription.RequestMeta{})
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	goPlan := makePlan("Go", "19", false, subscription.PurchaseRequirement{})
	maxPlan := makePlan("Max", "99", false, subscription.PurchaseRequirement{})
	ultra := makePlan("Ultra", "199", false, subscription.PurchaseRequirement{
		Kind: subscription.RequirePurchases, PlanIDs: []uuid.UUID{maxPlan.ID}, Count: 5,
	})
	pack := makePlan("Boost", "5", true, subscription.PurchaseRequirement{
		Kind: subscription.RequirePaidActive, PlanIDs: []uuid.UUID{maxPlan.ID, ultra.ID},
	})
	exclusive := makePlan("Exclusive", "35", true, subscription.PurchaseRequirement{
		Kind: subscription.RequireActive, PlanIDs: []uuid.UUID{ultra.ID},
	})
	check := func(who Actor, target *subscription.Plan, met bool, progress int) PurchaseOption {
		t.Helper()
		opts, err := f.svc.PurchaseOptions(f.ctx, who.ID)
		if err != nil {
			t.Fatal(err)
		}
		for _, o := range opts.Plans {
			if o.Plan.ID != target.ID {
				continue
			}
			if o.Purchasable != met || o.Requirement == nil || o.Requirement.Met != met || o.Requirement.Progress != progress ||
				(!met && (o.Price != nil || len(o.Upgrades) != 0)) {
				t.Fatalf("unexpected %s offer %+v, requirement %+v", target.Name, o, o.Requirement)
			}
			return o
		}
		t.Fatalf("missing %s", target.Name)
		return PurchaseOption{}
	}
	buy := func(target *subscription.Plan, source *uuid.UUID, allowed bool) *PurchaseResult {
		t.Helper()
		before := f.wallet(user.ID)
		res, err := f.svc.Purchase(f.ctx, user, PurchaseInput{PlanID: target.ID, ExpectedPrice: *target.ListPrice, FromSubscriptionID: source}, RequestMeta{})
		if !allowed {
			if errCode(err) != "purchase_requirement_not_met" || f.wallet(user.ID).Balance != before.Balance {
				t.Fatalf("unexpected purchase of %s: %v", target.Name, err)
			}
			return nil
		}
		if err != nil {
			t.Fatalf("purchase of %s failed: %v", target.Name, err)
		}
		return res
	}
	base := buy(goPlan, nil, true)
	check(user, pack, false, 0)
	buy(pack, nil, false)
	// Paying the difference to upgrade to Max does not count as a new order.
	upgraded := buy(maxPlan, &base.Subscription.ID, true)
	if upgraded.Action != subscription.PurchaseUpgrade {
		t.Fatal(upgraded.Action)
	}
	check(user, ultra, false, 0)
	check(user, pack, true, 0)
	now = upgraded.Subscription.EndsAt
	buy(pack, nil, false) // expired after the quote
	maxOrder := buy(maxPlan, nil, true)
	if maxOrder.Action != subscription.PurchaseNew {
		t.Fatal(maxOrder.Action)
	}
	for i := 0; i < 3; i++ {
		if buy(maxPlan, nil, true).Action != subscription.PurchaseRenew {
			t.Fatal("expected renewal")
		}
	}
	check(user, ultra, false, 4)
	buy(ultra, nil, false)
	buy(ultra, &maxOrder.Subscription.ID, false)
	last := buy(maxPlan, nil, true)
	offer := check(user, ultra, true, 5)
	if len(offer.Upgrades) == 0 || offer.Plan.Stock != 25 {
		t.Fatal("upgrade should unlock and rejected orders must preserve stock")
	}
	check(other, ultra, false, 0)
	check(user, exclusive, false, 0)
	buy(exclusive, nil, false)
	now = last.Subscription.EndsAt
	check(user, ultra, true, 5) // Max no longer active, loyalty retained
	check(user, pack, false, 0)
	u := buy(ultra, nil, true)
	check(user, exclusive, true, 0)
	check(user, pack, true, 0)
	now = u.Subscription.EndsAt.Add(-time.Hour)
	first := buy(exclusive, nil, true)
	second := buy(exclusive, nil, true)
	if first.Subscription.ID == second.Subscription.ID {
		t.Fatal("independent top-ups should stack")
	}
	now = u.Subscription.EndsAt
	check(user, exclusive, false, 0)
	buy(exclusive, nil, false)
	buy(pack, nil, false)
	live, err := subscription.LiveSubscriptionsTx(f.ctx, f.pool, user.ID, now)
	if err != nil || len(live) != 2 || live[0].PlanID != exclusive.ID || live[1].PlanID != exclusive.ID {
		t.Fatalf("previously purchased packs must remain usable: %v %v", live, err)
	}
	f.checkLedger(user.ID)
}

func TestPurchaseRequirementGrantRenewalAndCancellation(t *testing.T) {
	f := newFixture(t)
	h := newHTTP(t, f)
	user, admin := f.user(identity.RoleUser), f.user(identity.RoleSystemAdmin)
	f.credit(user.ID, "80")
	a := subscription.Actor{ID: admin.ID, Name: admin.Name}
	svc := subscription.NewService(f.pool, audit.NewRecorder(f.pool, slog.Default()), slog.Default())
	month, err := svc.CreatePlan(f.ctx, a, subscription.PlanInput{
		Name: "Monthly", Duration: "30d", ListPrice: ptrAmount("5"), Models: []string{"m"},
		Rules: []subscription.Rule{{ID: "total", Meter: subscription.MeterCharge, Limit: "10", Window: subscription.Window{Kind: subscription.WindowLifetime}}},
	}, subscription.RequestMeta{})
	if err != nil {
		t.Fatal(err)
	}
	hidden := campaignPlan(t, f, 2, true)
	setup := func(kind string) *subscription.Plan {
		t.Helper()
		p := campaignPlan(t, f, 3, false)
		target, err := svc.UpdatePlan(f.ctx, a, p.ID, subscription.PlanPatch{
			Version: p.Version, PurchaseRequirement: &subscription.PurchaseRequirement{
				Kind: kind, PlanIDs: []uuid.UUID{hidden.ID, month.ID},
			},
		}, subscription.RequestMeta{})
		if err != nil {
			t.Fatal(err)
		}
		return target
	}
	paid, anyActive := setup(subscription.RequirePaidActive), setup(subscription.RequireActive)
	order := func(target *subscription.Plan, allowed bool) {
		t.Helper()
		code, body := h.do(user, identity.RoleUser, "POST", "/api/billing/purchase",
			map[string]any{"planId": target.ID, "expectedPrice": "5"})
		if allowed && code != 200 || !allowed && (code != 409 || errOf(body) != "purchase_requirement_not_met") {
			t.Fatalf("checkout allowed=%v: %d %v", allowed, code, body)
		}
	}
	grant := func() uuid.UUID {
		t.Helper()
		sub, _, err := svc.AdminGrant(f.ctx, a, user.ID, month.ID, 1, subscription.RequestMeta{})
		if err != nil {
			t.Fatal(err)
		}
		return sub.ID
	}
	id := grant()
	order(anyActive, true)
	order(paid, false)
	order(month, true) // renewal of the same originally gifted subscription
	code, body := h.do(user, identity.RoleUser, "GET", "/api/billing/purchase/options", nil)
	if code != 200 {
		t.Fatal(code, body)
	}
	found := false
	for _, raw := range body["plans"].([]any) {
		o := raw.(map[string]any)
		if o["plan"].(map[string]any)["id"] != paid.ID.String() {
			continue
		}
		found = true
		req := o["purchaseRequirement"].(map[string]any)
		names := req["planNames"].([]any)
		if req["met"] != true || len(names) != 1 || names[0] != month.Name || req["planIds"] != nil {
			t.Fatalf("unexpected requirement disclosure or qualification: %+v", req)
		}
	}
	if !found {
		t.Fatal("missing offer")
	}
	order(paid, true)
	if _, err := svc.Cancel(f.ctx, a, id, "test", subscription.RequestMeta{}); err != nil {
		t.Fatal(err)
	}
	order(anyActive, false)
	order(paid, false)
	grant()
	order(paid, false) // the cancelled subscription's payment cannot qualify the new gift
	f.checkLedger(user.ID)
}

func TestMemberQuotaCheckout(t *testing.T) {
	f := newFixture(t)
	h := newHTTP(t, f)
	user, admin := f.user(identity.RoleUser), f.user(identity.RoleSystemAdmin)
	a := subscription.Actor{ID: admin.ID, Name: admin.Name}
	svc := subscription.NewService(f.pool, audit.NewRecorder(f.pool, slog.Default()), slog.Default())
	f.credit(user.ID, "500")
	now := time.Now().UTC().Add(time.Minute).Truncate(time.Second)
	f.svc.now = func() time.Time { return now }
	config := defaultMembership()
	config.Started = now.Add(-time.Hour)
	enable := func(enabled bool) {
		t.Helper()
		config.Enabled = enabled
		raw, e := json.Marshal(config)
		if e != nil {
			t.Fatal(e)
		}
		if _, e = f.pool.Exec(f.ctx, `UPDATE membership_config SET settings=$1,version=version+1`, string(raw)); e != nil {
			t.Fatal(e)
		}
	}
	enable(true)
	grow := func(amount string) {
		t.Helper()
		if _, err := f.pool.Exec(f.ctx, `INSERT INTO membership_entries(id,user_id,source,amount_nano,created_at) VALUES($1,$2,'test',$3,$4)`, uuid.New(), user.ID, int64(amt(amount)), now); err != nil {
			t.Fatal(err)
		}
	}
	create := func(name, price, limit string, stackable bool, req subscription.PurchaseRequirement) *subscription.Plan {
		t.Helper()
		stock := int64(10)
		p, err := svc.CreatePlan(f.ctx, a, subscription.PlanInput{Name: name, Duration: "7d", ListPrice: ptrAmount(price), Stackable: stackable, Stock: &stock, PurchaseRequirement: req,
			Rules: []subscription.Rule{{ID: "total", Meter: subscription.MeterCharge, Limit: limit, Window: subscription.Window{Kind: subscription.WindowLifetime}}}}, subscription.RequestMeta{})
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	ultra := create("Ultra", "199", "350", false, subscription.PurchaseRequirement{})
	exclusive := create("Apex", "35", "227.5", true, subscription.PurchaseRequirement{Kind: subscription.RequireActive, PlanIDs: []uuid.UUID{ultra.ID}, MemberLevels: []int{5, 6}})
	pack := create("Boost", "5", "22.5", true, subscription.PurchaseRequirement{LevelLimits: []subscription.LevelLimit{
		{Level: 0, RuleID: "total", Limit: "22.50"}, {Level: 5, RuleID: "total", Limit: "23.75"}, {Level: 6, RuleID: "total", Limit: "24"},
	}})
	offer := func(p *subscription.Plan, met bool, want string) {
		t.Helper()
		status, result := h.do(user, identity.RoleUser, "GET", "/api/billing/purchase/options", nil)
		if status != 200 {
			t.Fatal(status, result)
		}
		for _, row := range result["plans"].([]any) {
			o := row.(map[string]any)
			plan := o["plan"].(map[string]any)
			if plan["id"] != p.ID.String() {
				continue
			}
			r := o["purchaseRequirement"].(map[string]any)
			if o["purchasable"] != met || r["levelLimits"] != nil || r["met"] != met || plan["rules"].([]any)[0].(map[string]any)["limit"] != want {
				t.Fatal(o)
			}
			return
		}
		t.Fatal("missing quote", p.Name)
	}
	buy := func(p *subscription.Plan, limit, conflict string) {
		t.Helper()
		before := f.wallet(user.ID).Balance
		payload := map[string]any{"planId": p.ID, "expectedPrice": p.ListPrice.String()}
		if limit != "" {
			payload["expectedLimits"] = map[string]string{"total": limit}
		}
		status, result := h.do(user, identity.RoleUser, "POST", "/api/billing/purchase", payload)
		if conflict != "" {
			if status != 409 || errOf(result) != conflict || f.wallet(user.ID).Balance != before {
				t.Fatal(status, result)
			}
		} else if status != 200 || f.wallet(user.ID).Balance != before-*p.ListPrice {
			t.Fatal(status, result)
		}
	}
	offer(pack, true, "22.50")
	buy(pack, "22.50", "")
	grow("10")
	offer(pack, true, "22.5") // unspecified level keeps the base quota
	offer(exclusive, false, "227.5")
	grow("490")
	offer(pack, true, "23.75")
	offer(exclusive, false, "227.5") // level alone cannot grant access
	buy(exclusive, "", "purchase_requirement_not_met")
	if _, _, err := svc.AdminGrant(f.ctx, a, user.ID, ultra.ID, 1, subscription.RequestMeta{}); err != nil {
		t.Fatal(err)
	}
	offer(exclusive, true, "227.5")
	buy(exclusive, "", "")
	buy(pack, "", "purchase_quota_changed")
	buy(pack, "90", "purchase_quota_changed")
	buy(pack, "23.75", "")
	grow("500")
	buy(pack, "23.75", "purchase_quota_changed")
	offer(pack, true, "24")
	buy(pack, "24", "")
	enable(false)
	offer(exclusive, false, "227.5")
	buy(exclusive, "", "purchase_requirement_not_met")
	offer(pack, true, "22.5")
	buy(pack, "24", "purchase_quota_changed")
	fresh, e := svc.GetPlan(f.ctx, pack.ID)
	if e != nil || fresh.Stock != 7 || fresh.Rules[0].Limit != "22.5" {
		t.Fatal(e, fresh)
	}
	// Removing the benefit, changing base limits and explicitly syncing them
	// cannot shrink a previously personalized subscription.
	fresh.Rules[0].Limit = "18"
	_, e = svc.UpdatePlan(f.ctx, a, pack.ID, subscription.PlanPatch{Version: fresh.Version, Rules: &fresh.Rules, PurchaseRequirement: &subscription.PurchaseRequirement{}, SyncSubscriptionLimits: true}, subscription.RequestMeta{})
	if e != nil {
		t.Fatal(e)
	}
	live, e := subscription.LiveSubscriptionsTx(f.ctx, f.pool, user.ID, now)
	if e != nil {
		t.Fatal(e)
	}
	want := map[string]int{"22.50": 1, "23.75": 1, "24": 1}
	for _, s := range live {
		if s.PlanID == pack.ID {
			want[s.Rules[0].Limit]--
		}
	}
	for k, n := range want {
		if n != 0 {
			t.Fatal("missing personalized snapshot", k, want)
		}
	}
	f.checkLedger(user.ID)
}
