package billing

import (
	"encoding/json"
	"log/slog"
	"testing"
	"time"

	"github.com/google/uuid"
	"omnigate/internal/audit"
	"omnigate/internal/identity"
	"omnigate/internal/platform/db"
	"omnigate/internal/subscription"
)

func TestPurchaseBasisIntegration(t *testing.T) {
	f := newFixture(t)
	a := f.user(identity.RoleSystemAdmin)
	u := f.user(identity.RoleUser)
	f.credit(u.ID, "1000")
	now := time.Now().UTC().Truncate(time.Second)
	f.svc.now = func() time.Time { return now }
	svc := subscription.NewService(f.pool, audit.NewRecorder(f.pool, slog.Default()), slog.Default())
	plan := func(name, price string) *subscription.Plan {
		t.Helper()
		p, err := svc.CreatePlan(f.ctx, subscription.Actor{ID: a.ID, Name: a.Name}, subscription.PlanInput{Name: name, Duration: "30d", Group: "测试", ListPrice: ptrAmount(price), Models: []string{"m"}, Rules: []subscription.Rule{{ID: "total", Meter: subscription.MeterCharge, Limit: "10", Window: subscription.Window{Kind: subscription.WindowLifetime}}}}, subscription.RequestMeta{})
		if err != nil {
			t.Fatal(err)
		}
		return p
	}
	starter, mid, top := plan("starter", "20"), plan("mid", "50"), plan("top", "100")
	buy := func(p *subscription.Plan, from *uuid.UUID, expected string) *PurchaseResult {
		t.Helper()
		result, err := f.svc.Purchase(f.ctx, u, PurchaseInput{PlanID: p.ID, ExpectedPrice: amt(expected), FromSubscriptionID: from}, RequestMeta{})
		if err != nil {
			t.Fatal(err)
		}
		if result.Price != amt(expected) {
			t.Fatalf("paid %s want %s", result.Price, expected)
		}
		return result
	}
	grant := func() uuid.UUID {
		t.Helper()
		var id uuid.UUID
		err := db.InTx(f.ctx, f.pool, func(tx db.Tx) error {
			sub, _, e := subscription.GrantTx(f.ctx, tx, now, u.ID, starter.ID, 1, subscription.SourceAdmin, uuid.NewString())
			if e == nil {
				id = sub.ID
			}
			return e
		})
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	check := func(p *subscription.Plan, from uuid.UUID, credit, price string, member bool) {
		t.Helper()
		opts, err := f.svc.PurchaseOptions(f.ctx, u.ID)
		if err != nil {
			t.Fatal(err)
		}
		for _, o := range opts.Plans {
			if o.Plan.ID != p.ID {
				continue
			}
			for _, q := range o.Upgrades {
				if q.FromSubscriptionID == from {
					if q.MemberDiscount != member {
						t.Fatalf("member discount marker=%t want %t", q.MemberDiscount, member)
					}
					if q.Credit != amt(credit) || q.Price != amt(price) {
						t.Fatalf("got %s credit, %s price; want %s, %s", q.Credit, q.Price, credit, price)
					}
					return
				}
			}
		}
		t.Fatal("upgrade missing")
	}
	start, end := now.Add(-time.Hour), now.Add(time.Hour)
	newCampaign(t, f, Campaign{StartsAt: &start, EndsAt: &end, Stock: 2, Trigger: &ActivityTrigger{Kind: "newDiscount", Count: 1, PlanIDs: []uuid.UUID{starter.ID}}, Rewards: []CampaignRewardItem{{Type: "discount"}}})
	first := buy(starter, nil, "19")
	id := first.Subscription.ID
	// Simulate a pre-migration order. A gift extension must not add upgrade credit.
	if _, err := f.pool.Exec(f.ctx, "DELETE FROM purchase_segments WHERE purchase_id=$1", first.ID); err != nil {
		t.Fatal(err)
	}
	now = now.Add(15 * 24 * time.Hour)
	if grant() != id {
		t.Fatal("gift did not renew starter")
	}
	check(mid, id, "9.50", "40.50", false)
	c := defaultMembership()
	c.Enabled = true
	c.Started = now.Add(-time.Hour)
	c.Levels[1].Rates = []MemberRate{{Group: "测试", New: 95, Renew: 90, Upgrade: 80}}
	raw, err := json.Marshal(c)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.pool.Exec(f.ctx, "UPDATE membership_config SET settings=$1,version=1", string(raw)); err != nil {
		t.Fatal(err)
	}
	if _, err = f.pool.Exec(f.ctx, "INSERT INTO membership_entries(id,user_id,source,amount_nano,created_at) VALUES($1,$2,'test',$3,$4)", uuid.New(), u.ID, int64(amt("10")), now); err != nil {
		t.Fatal(err)
	}
	renew := buy(starter, nil, "18")
	// The legacy paid order ends after 30 days. The following gifted month
	// cannot be used as a bridge to the paid renewal for weekly advances.
	if until, e := PaidThrough(f.ctx, f.pool, id, now); e != nil || !until.Equal(now.Add(15*24*time.Hour)) {
		t.Fatalf("legacy paid through %v: %v", until, e)
	}
	gap := now.Add(16 * 24 * time.Hour)
	if until, e := PaidThrough(f.ctx, f.pool, id, gap); e != nil || !until.Equal(gap) {
		t.Fatalf("gift counted as paid: %v: %v", until, e)
	}
	if until, e := PaidThrough(f.ctx, f.pool, id, now.Add(46*24*time.Hour)); e != nil || !until.Equal(renew.Subscription.EndsAt) {
		t.Fatalf("renewal paid through %v: %v", until, e)
	}
	check(mid, id, "27.50", "18", true)
	upgraded := buy(mid, &id, "18")
	check(top, id, "45.50", "43.60", true)
	// Replay the renewal and upgrade from historical purchases and their
	// audited expiry dates. The second upgrade should see identical credit.
	if _, err := f.pool.Exec(f.ctx, "DELETE FROM purchase_segments WHERE purchase_id IN ($1,$2)", renew.ID, upgraded.ID); err != nil {
		t.Fatal(err)
	}
	check(top, id, "45.50", "43.60", true)
	buy(top, &id, "43.60")
	now = now.Add(31 * 24 * time.Hour)
	gifted := grant()
	check(mid, gifted, "0", "40", true)
	now = now.Add(31 * 24 * time.Hour)
	start, end = now.Add(-time.Hour), now.Add(time.Hour)
	offer := newCampaign(t, f, Campaign{StartsAt: &start, EndsAt: &end, Stock: 2, Trigger: &ActivityTrigger{Kind: "newDiscount", Count: 1, PlanIDs: []uuid.UUID{starter.ID}}, Rewards: []CampaignRewardItem{{Type: "discount"}}})
	buy(starter, nil, "19")
	var stock int
	if err = f.pool.QueryRow(f.ctx, "SELECT stock FROM benefit_campaigns WHERE id=$1", offer.ID).Scan(&stock); err != nil || stock != 2 {
		t.Fatalf("membership price consumed promo: stock=%d err=%v", stock, err)
	}
}

func TestMemberDiscountComparesFinalAmounts(t *testing.T) {
	p := &subscription.Plan{Group: "custom", Duration: "30d", ListPrice: ptrAmount("200")}
	l := MemberLevel{Rates: []MemberRate{{Group: p.Group, New: 96}}}
	if price, member := purchasePrice(p, l, subscription.PurchaseNew, &Campaign{}); !member || price != amt("192") {
		t.Fatalf("member price should beat capped 95%% offer: %s, %t", price, member)
	}
	p.ListPrice = ptrAmount("10")
	if price, member := purchasePrice(p, l, subscription.PurchaseNew, &Campaign{}); member || price != amt("9.50") {
		t.Fatalf("expected campaign price: %s, %t", price, member)
	}
	if _, _, err := upgradePrice(p, l, amt("1200"), time.Now()); err == nil {
		t.Fatal("accepted an upgrade with no positive balance payable")
	}
}
