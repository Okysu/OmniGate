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
