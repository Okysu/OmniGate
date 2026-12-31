package billing

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"omnigate/internal/identity"
)

func (f *fixture) recharge(id uuid.UUID, amount string) uuid.UUID {
	f.t.Helper()
	_, entry, err := f.svc.AdjustWallet(f.ctx, f.user(identity.RoleSystemAdmin), id, AdjustInput{Amount: amt(amount), Note: "cash", Version: f.wallet(id).Version, Growth: true}, RequestMeta{})
	if err != nil {
		f.t.Fatal(err)
	}
	return entry.ID
}
func (f *fixture) redeem(u Actor, amount string) {
	f.t.Helper()
	_, codes := f.batch(BatchInput{Amount: amt(amount), Count: 1})
	if _, err := f.svc.Redeem(f.ctx, u, codes[0], RequestMeta{}); err != nil {
		f.t.Fatal(err)
	}
}

// refresh runs the automatic grants twice: a grant must never repeat.
func (f *fixture) refresh(u Actor, want string) {
	f.t.Helper()
	for range 2 {
		if err := f.svc.RefreshActivities(f.ctx); err != nil {
			f.t.Fatal(err)
		}
	}
	if got := f.wallet(u.ID).Balance; got != amt(want) {
		f.t.Fatalf("balance %s, want %s", got, want)
	}
}

func rechargeCampaign(t *testing.T, f *fixture, kind, amount, reward string, limit int) *Campaign {
	start := time.Now().UTC().Add(-time.Hour)
	return newCampaign(t, f, Campaign{Stock: -1, StartsAt: &start, Trigger: &ActivityTrigger{Kind: kind, Amount: amount, Auto: true}, PerUserLimit: limit, RewardType: "balance", Amount: amt(reward).String()})
}

func TestManualRechargeCounts(t *testing.T) {
	f := newFixture(t)
	u := f.user(identity.RoleUser)
	total := rechargeCampaign(t, f, "totalRecharge", "30", "1", 1)
	rechargeCampaign(t, f, "recharge", "20", "0.1", 5)
	rechargeCampaign(t, f, "firstRecharge", "5", "0.01", 1)
	f.credit(u.ID, "100") // a gift
	f.refresh(u, "100")
	f.recharge(u.ID, "10")
	f.refresh(u, "110.01") // first
	f.redeem(u, "20")
	f.refresh(u, "131.11") // single and accumulated, code and manual together
	refunded := f.recharge(u.ID, "25")
	f.refresh(u, "156.21")
	sum, err := total.rechargeTotal(f.ctx, f.pool, u.ID, time.Now())
	if err != nil || sum.total != amt("55") {
		t.Fatal(sum, err)
	}
	h := newHTTP(t, f)
	if status, v := h.do(f.user(identity.RoleSystemAdmin), identity.RoleSystemAdmin, "POST", "/api/admin/billing/membership/reverse", map[string]any{"id": refunded, "note": "refund"}); status != 200 {
		t.Fatal(status, v)
	}
	if sum, err = total.rechargeTotal(f.ctx, f.pool, u.ID, time.Now()); err != nil || sum.total != amt("30") {
		t.Fatal("refunded recharge counted", sum, err)
	}
}

// Recharges from before the fix were rewarded by hand.
func TestSettledRechargesAreNotRewardedAgain(t *testing.T) {
	f := newFixture(t)
	u := f.user(identity.RoleUser)
	f.recharge(u.ID, "50")
	if _, err := f.pool.Exec(f.ctx, "UPDATE membership_entries SET settled_at=$1", time.Now().UTC()); err != nil {
		t.Fatal(err)
	}
	low := rechargeCampaign(t, f, "totalRecharge", "30", "1", 1)
	rechargeCampaign(t, f, "totalRecharge", "100", "7", 1)
	rechargeCampaign(t, f, "recharge", "30", "0.1", 5)
	rechargeCampaign(t, f, "firstRecharge", "5", "0.01", 1)
	f.refresh(u, "50")
	if sum, err := low.rechargeTotal(f.ctx, f.pool, u.ID, time.Now()); err != nil || sum.total != amt("50") {
		t.Fatal("progress must include it", sum, err)
	}
	f.recharge(u.ID, "20")
	f.refresh(u, "70") // 70 in total: the 30 tier stays settled
	f.redeem(u, "30")
	f.refresh(u, "107.1") // reaches 100, and one single recharge of 30
}

func TestSettledTierKeepsEarlierCodeGrant(t *testing.T) {
	at := time.Unix(1000, 0)
	id := uuid.New()
	later := at.Add(time.Hour)
	list := []recharge{
		{user: id, at: at, amount: amt("30")},
		{user: id, at: at.Add(time.Minute), amount: amt("30"), settled: &later},
		{user: id, at: later.Add(time.Minute), amount: amt("30")},
		{user: uuid.New(), at: at, amount: amt("500")},
	}
	sum, err := sumRecharges(list, id, at, later.Add(time.Hour))
	if err != nil || sum.total != amt("90") {
		t.Fatal(sum, err)
	}
	// Code grant 1, by hand 1, after the upgrade 1.
	if got := sum.grants(amt("30"), 9); got != 2 {
		t.Fatal(got)
	}
	if got := sum.grants(amt("30"), 1); got != 1 {
		t.Fatal("the code already earned this tier", got)
	}
	if got := sum.grants(amt("50"), 1); got != 0 {
		t.Fatal("rewarded twice", got)
	}
	if got := sum.grants(amt("80"), 1); got != 1 {
		t.Fatal(got)
	}
}
