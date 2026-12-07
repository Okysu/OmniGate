package app_test

import (
	"context"
	"github.com/google/uuid"
	"log/slog"
	"omnigate/internal/audit"
	"omnigate/internal/billing"
	"omnigate/internal/money"
	"omnigate/internal/subscription"
	"omnigate/internal/usergroup"
	"testing"
	"time"
)

func TestGroupMonthlyCreditWithMultiplePlans(t *testing.T) {
	e := setupGateway(t)
	ctx := context.Background()
	group := e.newGroup(map[string]any{"name": "月度福利组"})
	other := e.newGroup(map[string]any{"name": "其他组"})
	admin := "/api/admin/groups/" + group
	uid := uuid.MustParse(e.userID(e.carol))
	svc := billing.NewService(e.pool, nil, slog.Default())
	before, err := svc.GetWallet(ctx, uid)
	if err != nil {
		t.Fatal(err)
	}
	e.moveUser(uid.String(), group)
	var plans []string
	for _, name := range []string{"编程福利", "图像福利"} {
		plan := e.mustDo(e.admin, "POST", "/api/admin/billing/plans", map[string]any{
			"name": name, "duration": "30d", "hidden": true, "models": []string{"m1"},
			"rules": []map[string]any{{"id": "total", "meter": "requests", "window": map[string]any{"kind": "lifetime"}, "limit": "10"}},
		}, 201)["id"].(string)
		e.mustDo(e.admin, "POST", admin+"/group-plan", map[string]any{"planId": plan, "enable": true}, 200)
		plans = append(plans, plan)
	}
	settings := e.mustDo(e.admin, "GET", admin+"/welfare", nil, 200)
	if len(settings["plans"].([]any)) != 2 || settings["monthlyCredit"] != "0" {
		t.Fatal(settings)
	}
	credit := func(c *client, amount, previous string, code int) {
		e.mustDo(c, "PUT", admin+"/monthly-credit", map[string]string{"amount": amount, "previous": previous}, code)
	}
	credit(e.carol, "5", "0", 403)
	credit(e.admin, "-1", "0", 422)
	credit(e.admin, "5.25", "0", 200)
	guest := e.h.newClient()
	landing := "/api/public/groups/" + group + "/join"
	e.mustDo(guest, "GET", landing, nil, 404)
	e.mustDo(e.admin, "PUT", admin+"/enrollment", map[string]any{
		"version": 0, "enabled": true, "reviewerId": uid, "fields": []any{},
	}, 200)
	info := e.mustDo(guest, "GET", landing, nil, 200)
	offers := info["plans"].([]any)
	if len(info) != 3 || info["name"] != "月度福利组" || info["monthlyCredit"] != "5.25" || len(offers) != 2 {
		t.Fatal(info)
	}
	for _, offer := range offers {
		p := offer.(map[string]any)
		if p["duration"] != "30d" || p["models"].([]any)[0] != "m1" || p["rules"].([]any)[0].(map[string]any)["limit"] != "10" {
			t.Fatal(p)
		}
	}
	e.mustDo(guest, "POST", "/api/groups/"+group+"/join", map[string]any{}, 401)
	credit(e.admin, "10", "0", 409)
	// 23:59 Beijing on the last day of the month.
	at := time.Date(2030, 1, 31, 15, 59, 0, 0, time.UTC)
	check := func(now time.Time, expected string) {
		t.Helper()
		if err := svc.RefreshGroupCredits(ctx, now); err != nil {
			t.Fatal(err)
		}
		w, err := svc.GetWallet(ctx, uid)
		if err != nil || w.Balance-before.Balance != money.MustParse(expected) {
			t.Fatalf("balance %v, expected increase %s: %v", w, expected, err)
		}
	}
	results := make(chan error, 2)
	for range 2 {
		go func() { results <- svc.RefreshGroupCredits(ctx, at) }()
	}
	for range 2 {
		if err := <-results; err != nil {
			t.Fatal(err)
		}
	}
	check(at, "5.25")
	credit(e.admin, "7", "5.25", 200)
	e.moveUser(uid.String(), other)
	e.moveUser(uid.String(), group)
	check(at, "5.25")
	e.moveUser(uid.String(), other)
	check(at.Add(time.Minute), "5.25")
	e.moveUser(uid.String(), group)
	check(at.Add(time.Minute), "12.25")
	e.mustDo(e.admin, "POST", admin+"/group-plan", map[string]any{"planId": plans[0], "enable": false}, 200)
	if items := e.mustDo(guest, "GET", landing, nil, 200)["plans"].([]any); len(items) != 1 {
		t.Fatal(items)
	}
	var active int
	if err := e.pool.QueryRow(ctx, `SELECT COUNT(*) FROM subscriptions WHERE user_id=$1 AND plan_id=$2 AND benefit_group_id=$3 AND status='active'`, uid, plans[1], group).Scan(&active); err != nil || active != 1 {
		t.Fatalf("remaining plan count %d: %v", active, err)
	}
	credit(e.admin, "0", "7", 200)
	check(at.AddDate(0, 2, 0), "12.25")
}

func TestGroupEnrollmentAndBenefits(t *testing.T) {
	e := setupGateway(t)
	ctx := context.Background()
	bob := e.h.newClient()
	bob.login("bob")
	reviewer := e.userID(bob)
	dave := e.h.newClient()
	dave.login("dave")
	student := e.userID(e.carol)
	group := e.newGroup(map[string]any{"name": "计算机协会"})
	other := e.newGroup(map[string]any{"name": "其他组"})
	admin := "/api/admin/groups/" + group
	join := "/api/groups/" + group + "/join"
	review := "/api/groups/" + group + "/applications/review"
	fields := []map[string]any{
		{"key": "number", "kind": "text", "label": "学号", "required": true, "unique": true, "pattern": "[A-Za-z0-9][0-9]{8}"},
		{"key": "contact", "kind": "email", "label": "联系邮箱", "required": false},
	}
	cfg := map[string]any{"version": 0, "enabled": true, "reviewerIds": []string{reviewer, e.userID(dave), student}, "fields": fields}
	e.mustDo(bob, "PUT", admin+"/enrollment", cfg, 403)
	e.mustDo(e.admin, "PUT", admin+"/enrollment", cfg, 200)
	e.mustDo(e.admin, "PUT", admin+"/enrollment", cfg, 409)
	settings := e.mustDo(e.admin, "GET", admin+"/welfare", nil, 200)["form"].(map[string]any)
	if ids := settings["reviewerIds"].([]any); len(ids) != 3 || ids[0] != reviewer {
		t.Fatal(settings)
	}
	for _, assigned := range []*client{bob, dave, e.carol} {
		e.mustDo(assigned, "GET", "/api/groups/"+other+"/applications", nil, 403)
		e.mustDo(assigned, "GET", "/api/groups/"+group+"/applications", nil, 200)
		if rows := e.mustDo(assigned, "GET", "/api/groups/review-assignments", nil, 200)["items"].([]any); len(rows) != 1 || rows[0].(map[string]any)["id"] != group {
			t.Fatal(rows)
		}
	}
	e.mustDo(e.admin, "PUT", admin+"/enrollment", map[string]any{"version": 1, "enabled": true, "reviewerId": reviewer, "fields": fields}, 422)
	e.mustDo(e.carol, "GET", join, nil, 200)
	e.mustDo(bob, "GET", "/api/groups/"+other+"/applications", nil, 403)
	plan := e.mustDo(e.admin, "POST", "/api/admin/billing/plans", map[string]any{"name": "公开套餐", "duration": "30d", "listPrice": "29", "models": []string{"m1"}, "rules": []map[string]any{
		{"id": "month", "meter": "requests", "window": map[string]any{"kind": "lifetime"}, "limit": "20"},
		{"id": "week", "meter": "requests", "window": map[string]any{"kind": "session", "duration": "7d"}, "limit": "10"},
	}}, 201)["id"]
	alice := e.userID(e.admin)
	e.moveUser(alice, group)
	old := e.mustDo(e.admin, "POST", "/api/admin/billing/subscriptions", map[string]any{"userId": alice, "planId": plan, "periods": 1}, 201)
	// A gift subsequently renewed with wallet funds belongs to its owner.
	e.moveUser(reviewer, group)
	personal := e.mustDo(e.admin, "POST", "/api/admin/billing/subscriptions", map[string]any{"userId": reviewer, "planId": plan, "periods": 1}, 201)
	e.credit(reviewer, "29")
	e.mustDo(bob, "POST", "/api/billing/purchase", map[string]any{"planId": plan, "expectedPrice": "29"}, 200)
	req := map[string]any{"planId": plan, "enable": true, "adopt": true, "preview": true}
	preview := e.mustDo(e.admin, "POST", admin+"/group-plan", req, 200)
	if preview["adopted"] != float64(1) || preview["created"] != float64(1) {
		t.Fatalf("preview %v", preview)
	}
	req["preview"] = false
	e.mustDo(e.admin, "POST", admin+"/group-plan", req, 200)
	var standalone bool
	if err := e.pool.QueryRow(ctx, `SELECT benefit_group_id IS NULL FROM subscriptions WHERE id=$1`, personal["id"]).Scan(&standalone); err != nil || !standalone {
		t.Fatalf("paid subscription ownership: %t, %v", standalone, err)
	}
	own := func(c *client) map[string]any {
		list := e.mustDo(c, "GET", "/api/billing/subscriptions", nil, 200)["items"].([]any)
		if len(list) != 1 {
			t.Fatalf("subscriptions: %v", list)
		}
		return list[0].(map[string]any)
	}
	if s := own(e.admin); s["id"] != old["id"] || s["endsAt"] != old["endsAt"] || s["benefitGroupId"] != group {
		t.Fatalf("adoption %v", s)
	}
	apply := func(c *client, number string, code int) {
		e.mustDo(c, "POST", join, map[string]any{"answers": map[string]string{"number": number}, "version": 1}, code)
	}
	decision := func(c *client, id, action string, code int) {
		var token any
		rows := e.mustDo(bob, "GET", "/api/groups/"+group+"/applications", nil, 200)["items"].([]any)
		for _, raw := range rows {
			row := raw.(map[string]any)
			if row["userId"] == id && row["submissionId"] != nil {
				token = row["submissionId"]
				break
			}
		}
		e.mustDo(c, "POST", review, map[string]any{"userId": id, "action": action, "submissionId": token}, code)
	}
	apply(e.carol, "Z09X21118", 422)
	apply(e.carol, "Z09421118", 200)
	decision(e.carol, student, "approved", 403)
	decision(dave, student, "approved", 200)
	orig := own(e.carol)
	if orig["benefitGroupId"] != group || orig["id"] == old["id"] {
		t.Fatal(orig)
	}
	decision(bob, student, "revoked", 200)
	if own(e.carol)["status"] != "cancelled" {
		t.Fatal("revoked benefit still active")
	}
	apply(e.carol, "160521118", 422)
	apply(e.carol, "Z09421118", 200)
	decision(bob, student, "approved", 200)
	if s := own(e.carol); s["id"] != orig["id"] || s["endsAt"] != orig["endsAt"] || s["status"] != "active" {
		t.Fatalf("rejoin %v", s)
	}
	apply(dave, "z09421118", 200)
	decision(dave, e.userID(dave), "approved", 403)
	decision(bob, e.userID(dave), "approved", 422)
	// Cross a cycle with an open weekly window and a partially used lifetime allowance.
	end := time.Now().UTC().Add(-time.Minute).Truncate(time.Second)
	start := end.Add(-30 * 24 * time.Hour)
	if _, err := e.pool.Exec(ctx, "UPDATE subscriptions SET starts_at=$2,ends_at=$3 WHERE id=$1", orig["id"], start, end); err != nil {
		t.Fatal(err)
	}
	for rule, ts := range map[string]time.Time{"week": end.Add(-time.Hour), "month": start} {
		if _, err := e.pool.Exec(ctx, "INSERT INTO quota_usage(subscription_id,rule_id,window_start,used) VALUES($1,$2,$3,$4)", orig["id"], rule, ts, "9"); err != nil {
			t.Fatal(err)
		}
	}
	s := own(e.carol)
	for _, item := range s["rules"].([]any) {
		r := item.(map[string]any)
		if (r["id"] == "month" && r["used"] != "0") || (r["id"] == "week" && r["used"] != "9") {
			t.Fatalf("renewed usage %v", r)
		}
	}
	svc := subscription.NewService(e.pool, nil, slog.Default())
	if err := svc.RecordUsage(ctx, subscription.RecordInput{SubscriptionID: uuid.MustParse(orig["id"].(string)), RequestID: "late-group-request", Model: "m1", At: end.Add(-time.Second)}); err != nil {
		t.Fatal(err)
	}
	for _, item := range own(e.carol)["rules"].([]any) {
		r := item.(map[string]any)
		if (r["id"] == "month" && r["used"] != "0") || (r["id"] == "week" && r["used"] != "10") {
			t.Fatalf("late charge: %v", r)
		}
	}
	if _, err := e.pool.Exec(ctx, "UPDATE group_applications SET valid_until=$3 WHERE group_id=$1 AND user_id=$2", group, student, end); err != nil {
		t.Fatal(err)
	}
	if live, err := svc.LiveSubscriptions(ctx, uuid.MustParse(student), time.Now()); err != nil || len(live) != 0 {
		t.Fatalf("expired member before sweep: %v %v", live, err)
	}
	groups := usergroup.NewService(e.pool, audit.NewRecorder(e.pool, slog.Default()), slog.Default())
	if err := groups.ExpireMemberships(ctx, time.Now()); err != nil {
		t.Fatal(err)
	}
	if own(e.carol)["status"] != "cancelled" {
		t.Fatal("expired qualification still active")
	}
	cfg["reviewerIds"] = []string{reviewer}
	cfg["version"] = 1
	e.mustDo(e.admin, "PUT", admin+"/enrollment", cfg, 200)
	e.mustDo(dave, "GET", "/api/groups/"+group+"/applications", nil, 403)
	e.mustDo(e.carol, "GET", "/api/groups/"+group+"/applications", nil, 403)
	if s["id"] != orig["id"] || s["status"] != "active" || s["endsAt"] == orig["endsAt"] {
		t.Fatal(s)
	}
}
