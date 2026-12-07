package app_test

import (
	"context"
	"github.com/google/uuid"
	"log/slog"
	"omnigate/internal/audit"
	"omnigate/internal/subscription"
	"omnigate/internal/usergroup"
	"testing"
	"time"
)

func TestGroupEnrollmentAndBenefits(t *testing.T) {
	e := setupGateway(t)
	ctx := context.Background()
	bob := e.h.newClient()
	bob.login("bob")
	reviewer := e.userID(bob)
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
	cfg := map[string]any{"version": 0, "enabled": true, "reviewerId": reviewer, "fields": fields}
	e.mustDo(bob, "PUT", admin+"/enrollment", cfg, 403)
	e.mustDo(e.admin, "PUT", admin+"/enrollment", cfg, 200)
	e.mustDo(e.admin, "PUT", admin+"/enrollment", cfg, 409)
	e.mustDo(e.carol, "GET", join, nil, 200)
	e.mustDo(bob, "GET", "/api/groups/"+other+"/applications", nil, 403)
	plan := e.mustDo(e.admin, "POST", "/api/admin/billing/plans", map[string]any{"name": "国模福利", "duration": "30d", "hidden": true, "models": []string{"m1"}, "rules": []map[string]any{
		{"id": "month", "meter": "requests", "window": map[string]any{"kind": "lifetime"}, "limit": "20"},
		{"id": "week", "meter": "requests", "window": map[string]any{"kind": "session", "duration": "7d"}, "limit": "10"},
	}}, 201)["id"]
	alice := e.userID(e.admin)
	e.moveUser(alice, group)
	old := e.mustDo(e.admin, "POST", "/api/admin/billing/subscriptions", map[string]any{"userId": alice, "planId": plan, "periods": 1}, 201)
	req := map[string]any{"planId": plan, "enable": true, "adopt": true, "preview": true}
	preview := e.mustDo(e.admin, "POST", admin+"/group-plan", req, 200)
	if preview["adopted"] != float64(1) {
		t.Fatalf("preview %v", preview)
	}
	req["preview"] = false
	e.mustDo(e.admin, "POST", admin+"/group-plan", req, 200)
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
	decision(bob, student, "approved", 200)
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
	dave := e.h.newClient()
	dave.login("dave")
	apply(dave, "z09421118", 200)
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
	if s["id"] != orig["id"] || s["status"] != "active" || s["endsAt"] == orig["endsAt"] {
		t.Fatal(s)
	}
}
