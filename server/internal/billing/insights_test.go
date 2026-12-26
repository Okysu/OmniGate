package billing

import (
	"net/http"
	"testing"
	"time"

	"github.com/google/uuid"

	"omnigate/internal/authz"
	"omnigate/internal/identity"
	"omnigate/internal/pricing"
	"omnigate/internal/subscription"
	"omnigate/internal/usergroup"
)

func TestPurchaseInsightsOwnerPricingAndFilters(t *testing.T) {
	f := newFixture(t)
	owner, other, admin := f.user(identity.RoleUser), f.user(identity.RoleUser), f.user(identity.RoleSystemAdmin)
	prices := pricing.NewService(f.pool, f.svc.rec)
	f.svc.UseInsightPricing(prices, usergroup.NewService(f.pool, f.svc.rec, f.svc.log))
	_, err := prices.Create(f.ctx, &authz.Principal{UserID: admin.ID, Role: identity.RoleSystemAdmin}, pricing.CreateInput{Kind: pricing.KindSell, Model: "m", InputPerM: "1", CacheReadPerM: "0.1", OutputPerM: "5"}, "", "")
	if err != nil {
		t.Fatal(err)
	}
	subs := subscription.NewService(f.pool, f.svc.rec, f.svc.log)
	p, err := subs.CreatePlan(f.ctx, subscription.Actor{ID: admin.ID, Name: admin.Name}, subscription.PlanInput{
		Name: "Replay", ListPrice: ptrAmount("5"), Duration: "30d", Models: []string{"m"},
		Rules: []subscription.Rule{{ID: "week", Meter: subscription.MeterCharge, Limit: "10", Window: subscription.Window{Kind: subscription.WindowSession, Duration: "7d"}}},
	}, subscription.RequestMeta{})
	if err != nil {
		t.Fatal(err)
	}
	now := f.svc.now()
	logRow := func(user uuid.UUID, at time.Time, tier string, status int, debit, quota int64) {
		t.Helper()
		_, err := f.pool.Exec(f.ctx, `INSERT INTO request_logs (id,started_at,request_id,user_id,inbound,model,served_model,status_code,duration_ms,channel_tier,
			input_tokens,cache_read_tokens,output_tokens,charge_nano,quota_charge_nano)
			VALUES ($1,$2,$3,$4,'openai.chat','alias','m',$5,100,$6,100000,4000000,100000,$7,$8)`,
			uuid.New(), at, uuid.NewString(), user, status, tier, debit, quota)
		if err != nil {
			t.Fatal(err)
		}
	}
	for i := 1; i <= 4; i++ {
		logRow(owner.ID, now.Add(-time.Duration(i)*time.Hour), "platform", 200, 10, 0)
	}
	logRow(owner.ID, now.Add(-time.Hour), "platform", 200, 0, 20)
	logRow(owner.ID, now.Add(-time.Hour), "own", 200, 10, 0)
	logRow(owner.ID, now.Add(-time.Hour), "shared", 200, 10, 0)
	logRow(owner.ID, now.Add(-time.Hour), "platform", 500, 10, 0)
	logRow(owner.ID, now.Add(-time.Hour), "platform", 200, 0, 0)
	logRow(owner.ID, now.Add(-31*24*time.Hour), "platform", 200, 10, 0)
	logRow(other.ID, now.Add(-time.Hour), "platform", 200, 10, 0)
	h := newHTTP(t, f)
	code, body := h.do(owner, identity.RoleUser, http.MethodGet, "/api/billing/purchase/insights?userId="+other.ID.String(), nil)
	items, _ := body["plans"].([]any)
	if code != 200 || len(items) != 1 {
		t.Fatalf("status %d response %v", code, body)
	}
	item := items[0].(map[string]any)
	est, _ := item["tokenEstimates"].(map[string]any)
	// One request costs 0.1 + 0.4 + 0.5 = 1 under today's prices. Its
	// historical wallet / subscription debit is intentionally different.
	if item["planId"] != p.ID.String() || item["requests"] != float64(5) || item["walletOnlyTotal"] != nil || est["week"] != float64(42_000_000) {
		t.Fatal(item)
	}
	code, body = h.do(admin, identity.RoleSystemAdmin, http.MethodGet, "/api/billing/purchase/insights?userId="+owner.ID.String(), nil)
	if code != 200 || len(body["plans"].([]any)) != 0 {
		t.Fatalf("admin got another account's history %d %v", code, body)
	}
}
