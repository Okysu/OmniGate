package billing

import (
	"context"
	"strings"
	"testing"

	"omnigate/internal/identity"
)

func TestReferralBindAndBackfill(t *testing.T) {
	f := newFixture(t)
	h := newHTTP(t, f)
	admin, inviter, friend := f.user(identity.RoleSystemAdmin), f.user(identity.RoleUser), f.user(identity.RoleUser)
	cfg := ReferralConfig{Enabled: true, Rate: "12.5", RateBP: 1250, MinRecharge: amt("10")}
	f.svc.UseReferral(func(context.Context) ReferralConfig { return cfg })
	_, codes := f.batch(BatchInput{Amount: amt("30"), Count: 3})
	_, small := f.batch(BatchInput{Amount: amt("5"), Count: 1})
	redeem := func(code string) {
		t.Helper()
		if _, err := f.svc.Redeem(f.ctx, friend, code, RequestMeta{}); err != nil {
			t.Fatal(err)
		}
	}
	f.credit(friend.ID, "100")
	redeem(small[0])
	redeem(codes[0])
	const path = "/api/admin/billing/referral/bind"
	in := map[string]any{"inviterId": inviter.ID, "inviteeId": friend.ID, "backfill": true}
	if status, _ := h.do(friend, identity.RoleUser, "POST", path+"?dryRun=true", in); status != 403 {
		t.Fatal(status)
	}
	call := func(dry bool, want int) map[string]any {
		t.Helper()
		url := path
		if dry {
			url += "?dryRun=true"
		}
		status, res := h.do(admin, identity.RoleSystemAdmin, "POST", url, in)
		if status != want {
			t.Fatalf("%s %d: %v", url, status, res)
		}
		return res
	}
	call(false, 422)
	p := call(true, 200)
	if p["total"] != "3.75" || p["alreadyBound"] != false || p["ineligible"] != float64(1) {
		t.Fatal(p)
	}
	in["previewKey"] = p["previewKey"]
	redeem(codes[1])
	call(false, 409)
	info, err := f.svc.ReferralInfo(f.ctx, inviter.ID)
	if err != nil || info.InvitedCount != 0 || f.wallet(inviter.ID).Balance != 0 {
		t.Fatalf("preview wrote data: %+v %v", info, err)
	}
	// Bind first, then retroactively credit the two past redemptions. A
	// regular recharge in between must never be paid twice.
	in["backfill"] = false
	in["previewKey"] = call(true, 200)["previewKey"]
	call(false, 200)
	redeem(codes[2])
	in["backfill"] = true
	p = call(true, 200)
	if p["total"] != "7.5" || p["alreadyBound"] != true || p["alreadyPaid"] != float64(1) || len(p["items"].([]any)) != 2 {
		t.Fatal(p)
	}
	in["previewKey"] = p["previewKey"]
	cfg.Rate, cfg.RateBP = "10", 1000
	call(false, 409)
	cfg.Rate, cfg.RateBP = "12.5", 1250
	call(false, 200)
	call(false, 409)
	if got := call(true, 200); got["total"] != "0" || got["alreadyPaid"] != float64(3) {
		t.Fatal(got)
	}
	if f.wallet(inviter.ID).Balance != amt("11.25") || f.wallet(friend.ID).Balance != amt("195") {
		t.Fatal("incorrect wallet amounts")
	}
	info, err = f.svc.ReferralInfo(f.ctx, inviter.ID)
	if err != nil || info.PaidInvitees != 1 || info.RebateTotal != amt("11.25") {
		t.Fatalf("referrals %+v %v", info, err)
	}
	var n int
	if err := f.pool.QueryRow(f.ctx, `SELECT count(*) FROM referral_rebates b JOIN ledger_entries l ON l.id=b.ledger_entry_id
		WHERE l.created_by=$1 AND l.amount_nano=b.rebate_nano AND l.ref_type='referral'`, admin.ID).Scan(&n); err != nil || n != 2 {
		t.Fatalf("admin credits %d %v", n, err)
	}
	if err := f.pool.QueryRow(f.ctx, `SELECT count(*) FROM audit_logs WHERE action=$1`, ActionReferralBind).Scan(&n); err != nil || n != 2 {
		t.Fatalf("audits %d %v", n, err)
	}
}

func TestReferralBindingSafetyAndSpark(t *testing.T) {
	f := newFixture(t)
	h := newHTTP(t, f)
	admin, a, b, c := f.user(identity.RoleSystemAdmin), f.user(identity.RoleUser), f.user(identity.RoleUser), f.user(identity.RoleUser)
	in := bindReferralInput{InviterID: a.ID, InviteeID: b.ID, Backfill: true}
	check := func(in bindReferralInput, want string) {
		t.Helper()
		_, err := f.svc.adminBindReferral(f.ctx, admin, in, true, RequestMeta{})
		if err == nil || (want != "" && !strings.Contains(err.Error(), want)) {
			t.Fatalf("expected %q: %v", want, err)
		}
	}
	check(in, "仅补绑定")
	check(bindReferralInput{InviterID: b.ID, InviteeID: b.ID}, "不同")
	cfg := ReferralConfig{Enabled: true, Rate: "12", RateBP: 1200}
	f.svc.UseReferral(func(context.Context) ReferralConfig { return cfg })
	_, codes := f.batch(BatchInput{Amount: amt("10"), Count: 1})
	if _, err := f.svc.Redeem(f.ctx, b, codes[0], RequestMeta{}); err != nil {
		t.Fatal(err)
	}
	body := map[string]any{"title": "星火补发", "status": "active", "stock": 2, "perUserLimit": 1, "conditions": map[string]int{"minPaidInvitees": 1}, "rewards": []map[string]any{{"type": "balance", "amount": "5"}}}
	if status, result := h.do(admin, identity.RoleSystemAdmin, "POST", "/api/admin/benefits/campaigns", body); status != 200 {
		t.Fatalf("tier: %d %v", status, result)
	}
	preview, err := f.svc.adminBindReferral(f.ctx, admin, in, true, RequestMeta{})
	if err != nil {
		t.Fatal(err)
	}
	in.PreviewKey = preview.PreviewKey
	if _, err := f.svc.adminBindReferral(f.ctx, admin, in, false, RequestMeta{}); err != nil {
		t.Fatal(err)
	}
	if f.wallet(a.ID).Balance != amt("6.2") {
		t.Fatal("expected direct rebate + one Spark reward")
	}
	check(bindReferralInput{InviterID: c.ID, InviteeID: b.ID}, "已有其他邀请人")
	code, err := f.svc.InviteCode(f.ctx, b.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err = f.svc.BindReferral(f.ctx, c.ID, code); err != nil {
		t.Fatal(err)
	}
	check(bindReferralInput{InviterID: c.ID, InviteeID: a.ID}, "循环邀请")
	other := f.user(identity.RoleUser)
	if _, err = f.pool.Exec(f.ctx, "INSERT INTO workspace_links(workspace_id,person_id) VALUES($1,$2)", other.ID, a.ID); err != nil {
		t.Fatal(err)
	}
	check(bindReferralInput{InviterID: a.ID, InviteeID: other.ID}, "自己的工作区")
}
