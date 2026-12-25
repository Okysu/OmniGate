package billing

import (
	"log/slog"
	"testing"
	"time"

	"github.com/google/uuid"
	"omnigate/internal/audit"
	"omnigate/internal/identity"
	"omnigate/internal/protocol"
	"omnigate/internal/subscription"
)

func TestActivityRecharge(t *testing.T) {
	f := newFixture(t)
	u := f.user(identity.RoleUser)
	start := time.Now().UTC().Add(-time.Hour)
	c := newCampaign(t, f, Campaign{Stock: 5, StartsAt: &start, Trigger: &ActivityTrigger{Kind: "totalRecharge", Amount: "10", Auto: true}, PerUserLimit: 3, Rewards: []CampaignRewardItem{{Type: "balance", Amount: "1"}, {Type: "badge", Kind: "初见"}}})
	f.credit(u.ID, "100")
	claim := func() error { _, e := f.svc.ClaimCampaign(f.ctx, u, c.ID, uuid.New(), 0, RequestMeta{}); return e }
	if errCode(claim()) != "campaign_not_eligible" {
		t.Fatal("manual credit counted")
	}
	_, codes := f.batch(BatchInput{Amount: amt("5"), Count: 4})
	for i, code := range codes {
		if _, e := f.svc.Redeem(f.ctx, u, code, RequestMeta{}); e != nil {
			t.Fatal(e)
		}
		for range 2 {
			if e := f.svc.RefreshActivities(f.ctx); e != nil {
				t.Fatal(e)
			}
		}
		if got := f.wallet(u.ID).Balance.String(); got != []string{"105", "111", "116", "122"}[i] {
			t.Fatalf("balance %s", got)
		}
	}
	if errCode(claim()) != "campaign_not_eligible" {
		t.Fatal("payment reused")
	}
	late := time.Now().UTC()
	c2 := newCampaign(t, f, Campaign{Stock: -1, StartsAt: &late, Trigger: &ActivityTrigger{Kind: "firstRecharge", Amount: "1"}, RewardType: "balance", Amount: "1"})
	if _, e := f.svc.ClaimCampaign(f.ctx, u, c2.ID, uuid.New(), 0, RequestMeta{}); errCode(e) != "campaign_not_eligible" {
		t.Fatal("historical payment", e)
	}
}
func TestActivityPurchase(t *testing.T) {
	f := newFixture(t)
	u := f.user(identity.RoleUser)
	start := time.Now().UTC().Add(-time.Hour)
	p := campaignPlan(t, f, 5, false)
	f.credit(u.ID, "20")
	makeTier := func() *Campaign {
		return newCampaign(t, f, Campaign{Stock: -1, StartsAt: &start, Trigger: &ActivityTrigger{Kind: "new", Count: 2, PlanIDs: []uuid.UUID{p.ID}, Exclusive: "test"}, Rewards: []CampaignRewardItem{{Type: "extend", PlanIDs: []uuid.UUID{p.ID}, Quantity: 3}}})
	}
	c := makeTier()
	other := makeTier()
	for i := 1; i <= 2; i++ {
		if _, e := f.svc.Purchase(f.ctx, u, PurchaseInput{PlanID: p.ID, ExpectedPrice: amt("5")}, RequestMeta{}); e != nil {
			t.Fatal(e)
		}
		_, total, e := f.svc.activityRecipients(f.ctx, c)
		if e != nil || total != i-1 {
			t.Fatalf("preview %d %v", total, e)
		}
	}
	g, e := f.svc.ClaimCampaign(f.ctx, u, c.ID, uuid.New(), 0, RequestMeta{})
	if e != nil || g.Rewards[0].SubscriptionID == nil {
		t.Fatal(e)
	}
	var end time.Time
	if e = f.pool.QueryRow(f.ctx, "SELECT ends_at FROM subscriptions WHERE id=$1", *g.Rewards[0].SubscriptionID).Scan(&end); e != nil || end.Before(start.AddDate(0, 0, 10)) {
		t.Fatal(end, e)
	}
	if _, e = f.svc.ClaimCampaign(f.ctx, u, other.ID, uuid.New(), 0, RequestMeta{}); errCode(e) != "campaign_not_eligible" {
		t.Fatal("exclusive", e)
	}
}

func TestActivityRestore(t *testing.T) {
	f := newFixture(t)
	u := f.user(identity.RoleUser)
	admin := f.user(identity.RoleSystemAdmin)
	svc := subscription.NewService(f.pool, audit.NewRecorder(f.pool, slog.Default()), slog.Default())
	plan, e := svc.CreatePlan(f.ctx, subscription.Actor{ID: admin.ID, Name: admin.Name}, subscription.PlanInput{Name: "Week", Duration: "30d", Models: []string{"m"}, ListPrice: ptrAmount("5"), Rules: []subscription.Rule{{ID: "weekly", Meter: subscription.MeterCharge, Limit: "80", Window: subscription.Window{Kind: subscription.WindowSession, Duration: "7d"}}}}, subscription.RequestMeta{})
	if e != nil {
		t.Fatal(e)
	}
	f.credit(u.ID, "20")
	purchase, e := f.svc.Purchase(f.ctx, u, PurchaseInput{PlanID: plan.ID, ExpectedPrice: amt("5")}, RequestMeta{})
	if e != nil {
		t.Fatal(e)
	}
	start := time.Now().Add(-time.Hour)
	c := newCampaign(t, f, Campaign{Stock: 1, StartsAt: &start, Trigger: &ActivityTrigger{Kind: "firstPurchase", Count: 1, Auto: true}, Rewards: []CampaignRewardItem{{Type: "restore", Kind: "weekly", PlanIDs: []uuid.UUID{plan.ID}, Quantity: 15}}})
	if _, n, e := f.svc.activityRecipients(f.ctx, c); e != nil || n != 0 {
		t.Fatal("full quota should wait", n, e)
	}
	sid := purchase.Subscription.ID
	if e = svc.Record(f.ctx, sid, uuid.NewString(), "m", protocol.Usage{}, amt("20"), time.Now()); e != nil {
		t.Fatal(e)
	}
	if e = f.svc.RefreshActivities(f.ctx); e != nil {
		t.Fatal(e)
	}
	var used string
	var end time.Time
	if e = f.pool.QueryRow(f.ctx, "SELECT CAST(q.used AS TEXT),s.ends_at FROM quota_usage q JOIN subscriptions s ON s.id=q.subscription_id WHERE q.subscription_id=$1", sid).Scan(&used, &end); e != nil || subscription.MustDec(used).String() != "8" || !end.Equal(purchase.Subscription.EndsAt) {
		t.Fatal(used, end, e)
	}
}

func TestPaidActiveSubscription(t *testing.T) {
	f := newFixture(t)
	u := f.user(identity.RoleUser)
	start := time.Now().UTC().Add(-time.Hour)
	p := campaignPlan(t, f, 10, false)
	other := campaignPlan(t, f, 10, false)
	admin := f.user(identity.RoleSystemAdmin)
	svc := subscription.NewService(f.pool, audit.NewRecorder(f.pool, slog.Default()), slog.Default())
	if _, _, e := svc.AdminGrant(f.ctx, subscription.Actor{ID: admin.ID, Name: admin.Name}, u.ID, p.ID, 1, subscription.RequestMeta{}); e != nil {
		t.Fatal(e)
	}
	tier := func(kind string) *Campaign {
		return newCampaign(t, f, Campaign{Stock: 2, StartsAt: &start, Trigger: &ActivityTrigger{Kind: kind, Count: 1, PlanIDs: []uuid.UUID{p.ID}, Exclusive: "xmas"}, RewardType: "balance", Amount: "1"})
	}
	c := tier("paidActive")
	f.credit(u.ID, "20")
	for i, plan := range []*subscription.Plan{other, p} {
		if _, e := f.svc.Purchase(f.ctx, u, PurchaseInput{PlanID: plan.ID, ExpectedPrice: amt("5")}, RequestMeta{}); e != nil {
			t.Fatal(e)
		}
		if _, n, e := f.svc.activityRecipients(f.ctx, c); e != nil || n != i {
			t.Fatalf("preview %d %v", n, e)
		}
	}
	if n, e := tier("active").earned(f.ctx, f.pool, u.ID, time.Now()); e != nil || n != 0 {
		t.Fatal(n, e)
	}
	if _, e := f.svc.ClaimCampaign(f.ctx, u, c.ID, uuid.New(), 0, RequestMeta{}); e != nil {
		t.Fatal(e)
	}
	if _, e := f.svc.ClaimCampaign(f.ctx, u, tier("paidActive").ID, uuid.New(), 0, RequestMeta{}); errCode(e) != "campaign_not_eligible" {
		t.Fatal(e)
	}
}

func TestPaidActiveAfterAdminGrantRenewal(t *testing.T) {
	f := newFixture(t)
	user, admin := f.user(identity.RoleUser), f.user(identity.RoleSystemAdmin)
	svc := subscription.NewService(f.pool, audit.NewRecorder(f.pool, slog.Default()), slog.Default())
	actor := subscription.Actor{ID: admin.ID, Name: admin.Name}
	plan, err := svc.CreatePlan(f.ctx, actor, subscription.PlanInput{
		Name: "Monthly", Duration: "30d", ListPrice: ptrAmount("5"), Models: []string{"m"},
		Rules: []subscription.Rule{{ID: "total", Meter: subscription.MeterCharge, Limit: "10", Window: subscription.Window{Kind: subscription.WindowLifetime}}},
	}, subscription.RequestMeta{})
	if err != nil {
		t.Fatal(err)
	}
	sub, _, err := svc.AdminGrant(f.ctx, actor, user.ID, plan.ID, 1, subscription.RequestMeta{})
	if err != nil {
		t.Fatal(err)
	}
	start := time.Now().UTC().Add(-time.Hour)
	c := newCampaign(t, f, Campaign{StartsAt: &start, Stock: 1, Trigger: &ActivityTrigger{Kind: "paidActive", Count: 1, PlanIDs: []uuid.UUID{plan.ID}}, RewardType: "balance", Amount: "1"})
	if _, err = f.svc.ClaimCampaign(f.ctx, user, c.ID, uuid.New(), 0, RequestMeta{}); errCode(err) != "campaign_not_eligible" {
		t.Fatalf("grant alone: %v", err)
	}
	f.credit(user.ID, "10")
	order, err := f.svc.Purchase(f.ctx, user, PurchaseInput{PlanID: plan.ID, ExpectedPrice: amt("5")}, RequestMeta{})
	if err != nil {
		t.Fatal(err)
	}
	if order.Action != subscription.PurchaseRenew || order.Subscription.ID != sub.ID || order.Price != amt("5") {
		t.Fatal("expected a paid renewal on the original subscription")
	}
	if _, n, err := f.svc.activityRecipients(f.ctx, c); err != nil || n != 1 {
		t.Fatalf("paid renewal preview: %d, %v", n, err)
	}
	if _, err = f.svc.ClaimCampaign(f.ctx, user, c.ID, uuid.New(), 0, RequestMeta{}); err != nil {
		t.Fatal(err)
	}
}

func TestHistoricalRechargeWindow(t *testing.T) {
	f := newFixture(t)
	u := f.user(identity.RoleUser)
	f.credit(u.ID, "100")
	_, codes := f.batch(BatchInput{Amount: amt("30"), Count: 1})
	if _, err := f.svc.Redeem(f.ctx, u, codes[0], RequestMeta{}); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	start, end := now.Add(-time.Hour), now.Add(time.Hour)
	if _, err := f.pool.Exec(f.ctx, "UPDATE redemptions SET created_at=$1 WHERE user_id=$2", start.Add(-time.Hour), u.ID); err != nil {
		t.Fatal(err)
	}
	makeTier := func(history bool) *Campaign {
		return newCampaign(t, f, Campaign{StartsAt: &start, EndsAt: &end, Stock: 3, PerUserLimit: 1, Trigger: &ActivityTrigger{Kind: "totalRecharge", Amount: "30", IncludeHistory: history, Auto: true}, RewardType: "balance", Amount: "1"})
	}
	regular, historical := makeTier(false), makeTier(true)
	for _, tc := range []struct {
		c    *Campaign
		want int
	}{{regular, 0}, {historical, 1}} {
		if _, n, e := f.svc.activityRecipients(f.ctx, tc.c); e != nil || n != tc.want {
			t.Fatalf("preview %d %v", n, e)
		}
	}
	for _, at := range []time.Time{start.Add(-time.Second), end} {
		if n, e := historical.earned(f.ctx, f.pool, u.ID, at); e != nil || n != 0 {
			t.Fatal(n, e)
		}
	}
	for range 2 {
		if e := f.svc.RefreshActivities(f.ctx); e != nil {
			t.Fatal(e)
		}
	}
	if got := f.wallet(u.ID).Balance.String(); got != "131" {
		t.Fatal(got)
	}
	http := newHTTP(t, f)
	code, out := http.do(u, identity.RoleUser, "GET", "/api/benefits/claims", nil)
	if code != 200 {
		t.Fatal(code, out)
	}
	totals := out["rechargeTotals"].(map[string]any)
	if totals[historical.ID.String()] != "30" || totals[regular.ID.String()] != "0" {
		t.Fatal(totals)
	}
	historical.Trigger.Kind = "recharge"
	if historical.validateActivity(0) == nil {
		t.Fatal("history on single recharge")
	}
}

func TestNewDiscountCheckout(t *testing.T) {
	f := newFixture(t)
	a, b, c := f.user(identity.RoleUser), f.user(identity.RoleUser), f.user(identity.RoleUser)
	p := campaignPlan(t, f, 10, false)
	start, end := time.Now().Add(-time.Hour), time.Now().Add(time.Hour)
	offer := newCampaign(t, f, Campaign{StartsAt: &start, EndsAt: &end, Stock: 2, Trigger: &ActivityTrigger{Kind: "newDiscount", Count: 1, PlanIDs: []uuid.UUID{p.ID}}, Rewards: []CampaignRewardItem{{Type: "discount"}}})
	if _, e := f.svc.ClaimCampaign(f.ctx, a, offer.ID, uuid.New(), 0, RequestMeta{}); e == nil {
		t.Fatal("manual claim")
	}
	quote := func(u Actor, want string) {
		opts, e := f.svc.PurchaseOptions(f.ctx, u.ID)
		if e != nil {
			t.Fatal(e)
		}
		for _, o := range opts.Plans {
			if o.Plan.ID == p.ID && o.Price != nil && *o.Price == amt(want) {
				return
			}
		}
		t.Fatal("missing price", want)
	}
	in := PurchaseInput{PlanID: p.ID, ExpectedPrice: amt("4.75")}
	if _, e := f.svc.Purchase(f.ctx, a, in, RequestMeta{}); e == nil {
		t.Fatal("empty wallet")
	}
	for _, u := range []Actor{a, b, c} {
		f.credit(u.ID, "20")
		quote(u, "4.75")
	}
	for _, u := range []Actor{a, b} {
		res, e := f.svc.Purchase(f.ctx, u, in, RequestMeta{})
		if e != nil || res.Price != amt("4.75") || res.Wallet.Balance != amt("15.25") {
			t.Fatal(res, e)
		}
		quote(u, "5")
	}
	if _, e := f.svc.Purchase(f.ctx, c, in, RequestMeta{}); errCode(e) != "price_changed" {
		t.Fatal("stale quote", e)
	}
	if discountPrice(amt("200")) != amt("195.05") {
		t.Fatal("cap")
	}
}

func TestPurchaseAfterFinishDepleted(t *testing.T) {
	f := newFixture(t)
	user, admin := f.user(identity.RoleUser), f.user(identity.RoleSystemAdmin)
	actor := subscription.Actor{ID: user.ID, Name: user.Name}
	svc := subscription.NewService(f.pool, audit.NewRecorder(f.pool, slog.Default()), slog.Default())
	p, err := svc.CreatePlan(f.ctx, subscription.Actor{ID: admin.ID, Name: admin.Name}, subscription.PlanInput{Name: "Monthly", AllowFinishDepleted: true, Duration: "30d", ListPrice: ptrAmount("5"), Models: []string{"m"}, Rules: []subscription.Rule{{ID: "total", Meter: subscription.MeterCharge, Limit: "10", Window: subscription.Window{Kind: subscription.WindowPeriod, Every: "30d"}}}}, subscription.RequestMeta{})
	if err != nil {
		t.Fatal(err)
	}
	f.credit(user.ID, "20")
	in := PurchaseInput{PlanID: p.ID, ExpectedPrice: amt("5")}
	first, err := f.svc.Purchase(f.ctx, user, in, RequestMeta{})
	if err != nil {
		t.Fatal(err)
	}
	if err = svc.Record(f.ctx, first.Subscription.ID, uuid.NewString(), "m", protocol.Usage{}, amt("10"), time.Now()); err != nil {
		t.Fatal(err)
	}
	if _, err = svc.FinishDepleted(f.ctx, actor, first.Subscription.ID, subscription.RequestMeta{}); err != nil {
		t.Fatal(err)
	}
	next, err := f.svc.Purchase(f.ctx, user, in, RequestMeta{})
	if err != nil {
		t.Fatal(err)
	}
	if next.Action != subscription.PurchaseNew || next.Subscription.ID == first.Subscription.ID || next.Subscription.Rules[0].Remaining != "10" || next.Wallet.Balance != amt("10") {
		t.Fatalf("expected a fresh full-price purchase, got %+v", next)
	}
}
