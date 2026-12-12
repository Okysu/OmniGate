package billing

import (
	"context"
	"testing"

	"github.com/google/uuid"
	"omnigate/internal/identity"
)

func TestSparkDirectOnlyAndBackfill(t *testing.T) {
	f := newFixture(t)
	h := newHTTP(t, f)
	admin := f.user(identity.RoleSystemAdmin)
	a, b, c, d := f.user(identity.RoleUser), f.user(identity.RoleUser), f.user(identity.RoleUser), f.user(identity.RoleUser)
	f.svc.UseReferral(func(context.Context) ReferralConfig { return ReferralConfig{Enabled: true, Rate: "12", RateBP: 1200} })
	bind := func(from, to Actor) {
		t.Helper()
		code, err := f.svc.InviteCode(f.ctx, from.ID)
		if err != nil {
			t.Fatal(err)
		}
		if err = f.svc.BindReferral(f.ctx, to.ID, code); err != nil {
			t.Fatal(err)
		}
	}
	bind(a, b)
	bind(b, c)
	bind(a, d)
	_, codes := f.batch(BatchInput{Amount: amt("10"), Count: 6})
	redeem := func(who Actor, i int) {
		t.Helper()
		if _, err := f.svc.Redeem(f.ctx, who, codes[i], RequestMeta{}); err != nil {
			t.Fatal(err)
		}
	}
	redeem(b, 0)
	redeem(b, 1)
	redeem(c, 2)
	info, err := f.svc.ReferralInfo(f.ctx, a.ID)
	if err != nil || info.PaidInvitees != 1 || info.InvitedCount != 2 || info.RebateTotal != amt("2.4") {
		t.Fatalf("direct only: %+v %v", info, err)
	}
	const base = "/api/admin/benefits/campaigns"
	body := map[string]any{"title": "星火计划", "status": "active", "stock": 2, "conditions": map[string]int{"minPaidInvitees": 1}, "rewards": []map[string]any{
		{"type": "balance", "amount": "5"}, {"type": "reset_card", "quantity": 1, "kind": "weekly", "validDays": 14}, {"type": "lottery", "quantity": 2},
	}}
	call := func(method, path string, obj any, want int) map[string]any {
		t.Helper()
		status, m := h.do(admin, identity.RoleSystemAdmin, method, path, obj)
		if status != want {
			t.Fatalf("%s %d: %v", path, status, m)
		}
		return m
	}
	body["perUserLimit"] = 2
	call("POST", base, body, 422)
	body["perUserLimit"] = 1
	tier := call("POST", base, body, 200)
	id := tier["id"].(string)
	path := base + "/" + id + "/spark"
	for _, method := range []string{"GET", "POST"} {
		if status, _ := h.do(a, identity.RoleUser, method, path, nil); status != 403 {
			t.Fatal(status)
		}
	}
	preview := call("GET", path, nil, 200)
	if preview["total"] != float64(2) || len(preview["items"].([]any)) != 2 || f.wallet(a.ID).Balance != amt("2.4") {
		t.Fatal(preview)
	}
	backfill := map[string]any{"version": preview["version"], "userIds": []uuid.UUID{a.ID, a.ID, c.ID, b.ID}}
	result := call("POST", path, backfill, 200)
	if len(result["granted"].([]any)) != 2 || len(result["failed"].(map[string]any)) != 1 || f.wallet(a.ID).Balance != amt("7.4") {
		t.Fatal(result)
	}
	call("POST", path, backfill, 409)
	if p := call("GET", path, nil, 200); p["total"] != float64(0) || p["available"] != false {
		t.Fatal(p)
	}
	var count int
	if err := f.pool.QueryRow(f.ctx, `SELECT count(*) FROM benefit_claims WHERE campaign_id=$1 AND reset_card_batch_id IS NOT NULL AND lottery_chances=2 AND ledger_id IS NOT NULL`, id).Scan(&count); err != nil || count != 2 {
		t.Fatal(count, err)
	}
	body["conditions"] = map[string]int{"minPaidInvitees": 2}
	body["stock"] = -1
	next := call("POST", base, body, 200)["id"].(string)
	claim := "/api/benefits/campaigns/" + next + "/claim"
	if status, _ := h.do(a, identity.RoleUser, "POST", claim, map[string]any{"requestId": uuid.New()}); status != 409 {
		t.Fatal(status)
	}
	redeem(d, 3)
	if got := f.wallet(a.ID).Balance; got != amt("13.6") {
		t.Fatalf("automatic grant: %v", got)
	}
	redeem(d, 4)
	if got := f.wallet(a.ID).Balance; got != amt("14.8") {
		t.Fatalf("duplicate grant: %v", got)
	}
	if status, _ := h.do(a, identity.RoleUser, "POST", claim, map[string]any{"requestId": uuid.New()}); status != 409 {
		t.Fatal(status)
	}
	if p := call("GET", base+"/"+next+"/spark", nil, 200); p["total"] != float64(0) {
		t.Fatal(p)
	}
	body["version"] = 1
	body["conditions"] = map[string]int{"minPaidInvitees": 3}
	call("PUT", base+"/"+next, body, 422)
}

func TestSparkLinkedWorkspacesAndSoldOutBundle(t *testing.T) {
	f := newFixture(t)
	a, b, c, sibling := f.user(identity.RoleUser), f.user(identity.RoleUser), f.user(identity.RoleUser), f.user(identity.RoleUser)
	f.svc.UseReferral(func(context.Context) ReferralConfig { return ReferralConfig{Enabled: true, Rate: "12", RateBP: 1200} })
	code, err := f.svc.InviteCode(f.ctx, a.ID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.pool.Exec(f.ctx, `INSERT INTO workspace_links(workspace_id,person_id) VALUES($1,$1),($2,$1),($3,$3),($4,$3)`, a.ID, sibling.ID, b.ID, c.ID); err != nil {
		t.Fatal(err)
	}
	plan := campaignPlan(t, f, 0, true)
	tier := newCampaign(t, f, Campaign{Stock: -1, Conditions: CampaignConditions{MinPaidInvitees: 1}, Rewards: []CampaignRewardItem{
		{Type: "balance", Amount: "10"}, {Type: "subscription", PlanID: &plan.ID},
	}})
	_, codes := f.batch(BatchInput{Amount: amt("10"), Count: 3})
	for i, u := range []Actor{b, c, sibling} {
		if err = f.svc.BindReferral(f.ctx, u.ID, code); err != nil {
			t.Fatal(err)
		}
		if _, err = f.svc.Redeem(f.ctx, u, codes[i], RequestMeta{}); err != nil || f.wallet(u.ID).Balance != amt("10") {
			t.Fatal(err)
		}
	}
	info, err := f.svc.ReferralInfo(f.ctx, a.ID)
	if err != nil || info.PaidInvitees != 1 || f.wallet(a.ID).Balance != info.RebateTotal {
		t.Fatalf("partial or duplicate grant: %+v %v", info, err)
	}
	h := newHTTP(t, f)
	admin := f.user(identity.RoleSystemAdmin)
	status, preview := h.do(admin, identity.RoleSystemAdmin, "GET", "/api/admin/benefits/campaigns/"+tier.ID.String()+"/spark", nil)
	if status != 200 || preview["available"] != false || preview["total"] != float64(1) || preview["stock"] != float64(0) {
		t.Fatal(status, preview)
	}
}
