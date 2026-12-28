package subscription

import (
	"testing"

	"github.com/google/uuid"

	"omnigate/internal/identity"
)

func TestPurchaseRequirementHTTP(t *testing.T) {
	f := newFixture(t)
	h := newHTTP(t, f)
	admin := f.user(identity.RoleSystemAdmin)
	const path = "/api/admin/billing/plans"
	source := f.plan(flexPlan())
	p := flexPlan()
	req := PurchaseRequirement{Kind: RequirePurchases, PlanIDs: []uuid.UUID{source.ID}, Count: 5}
	st, got := h.do(admin, identity.RoleSystemAdmin, "POST", path, map[string]any{
		"name": "Ultra", "duration": p.Duration, "rules": p.Rules, "models": p.Models, "purchaseRequirement": req,
	})
	if st != 201 {
		t.Fatalf("create: %d %v", st, got)
	}
	id := uuid.MustParse(got["id"].(string))
	patch := func(version int, value any) (int, map[string]any) {
		body := map[string]any{"version": version, "description": "Updated"}
		if value != nil {
			body["purchaseRequirement"] = value
		}
		return h.do(admin, identity.RoleSystemAdmin, "PATCH", path+"/"+id.String(), body)
	}
	for _, bad := range []PurchaseRequirement{
		{Kind: "unknown", PlanIDs: req.PlanIDs},
		{Kind: RequirePurchases, PlanIDs: req.PlanIDs, Count: 0},
		{Kind: RequirePurchases, Count: 5},
		{Kind: RequirePaidActive, PlanIDs: req.PlanIDs, Count: 1},
		{Kind: RequireActive, PlanIDs: []uuid.UUID{id}},
		{Kind: RequireActive, PlanIDs: []uuid.UUID{uuid.New()}},
		{Kind: RequireActive, PlanIDs: []uuid.UUID{source.ID, source.ID}},
		{PlanIDs: req.PlanIDs},
	} {
		st, got := patch(1, bad)
		if _, details := errOf(got); st != 422 || details["purchaseRequirement"] == nil {
			t.Fatalf("invalid rule %+v: %d %v", bad, st, got)
		}
	}
	st, got = patch(1, nil)
	saved, ok := got["purchaseRequirement"].(map[string]any)
	if st != 200 || !ok || saved["kind"] != RequirePurchases || saved["count"] != float64(5) || saved["planIds"].([]any)[0] != source.ID.String() {
		t.Fatalf("partial update: %d %v", st, got)
	}
	st, got = patch(2, map[string]any{})
	if rule, ok := got["purchaseRequirement"].(map[string]any); st != 200 || !ok || len(rule) != 0 {
		t.Fatalf("clear: %d %v", st, got)
	}
}

func TestPlanFilterScopeSearchAndPagination(t *testing.T) {
	f := newFixture(t)
	h := newHTTP(t, f)
	admin := f.user(identity.RoleSystemAdmin)
	makePlan := func(name, group, status string, activity bool) {
		p := flexPlan()
		p.Name, p.Group, p.Hidden, p.Status, p.AllowWeeklyFlex = name, group, activity, status, false
		if activity {
			p.ListPrice = nil
		}
		f.plan(p)
	}
	makePlan("Pro", "GPT", PlanActive, false)
	makePlan("Ultra", "GPT", PlanArchived, false)
	makePlan("Trial 50%", "跨年 2027", PlanActive, true)
	makePlan("Trial 100%", "跨年 2027", PlanActive, true)
	makePlan("Trial 500", "", PlanArchived, true)
	list := func(query string, total int) map[string]any {
		t.Helper()
		code, got := h.do(admin, identity.RoleSystemAdmin, "GET", "/api/admin/billing/plans"+query, nil)
		if code != 200 || got["total"] != float64(total) {
			t.Fatalf("%s: %d %v", query, code, got)
		}
		return got
	}
	if list("", 5)["summary"] != nil {
		t.Fatal("default clients should not need management data")
	}
	got := list("?scope=regular&group=GPT&page=2&pageSize=1", 2)
	if len(got["items"].([]any)) != 1 || len(got["summary"].(map[string]any)["groups"].([]any)) != 3 {
		t.Fatal(got)
	}
	list("?scope=regular&status=active&q=PRO", 1)
	list("?scope=activity&status=active&group=GPT", 0)
	list("?scope=activity&status=active&q=trial", 2)
	list("?scope=all&ungrouped=1", 1)
	list("?scope=all&q=50%25", 1)
	list("?scope=all&q=_", 0)
	if code, _ := h.do(admin, identity.RoleSystemAdmin, "GET", "/api/admin/billing/plans?scope=other", nil); code != 422 {
		t.Fatal(code)
	}
}

func TestPlanMemberLevelValidation(t *testing.T) {
	f := newFixture(t)
	if _, err := f.pool.Exec(f.ctx, `UPDATE membership_config SET settings=$1,version=1`, `{"enabled":true,"levels":[{"name":"Base"},{"name":"VIP"}]}`); err != nil {
		t.Fatal(err)
	}
	p := flexPlan()
	p.Stackable, p.AllowWeeklyFlex = true, false
	id := p.Rules[0].ID
	r := LevelLimit{Level: 1, RuleID: id, Limit: "22.75"}
	req := PurchaseRequirement{MemberLevels: []int{0, 1}, LevelLimits: []LevelLimit{r}}
	p.PurchaseRequirement = req
	plan := f.plan(p)
	next, ok := plan.AtLevel(ptr(1))
	if !ok || next.Rules[0].Limit != "22.75" || plan.Rules[0].Limit == "22.75" {
		t.Fatal("a tier must only affect the personalized copy")
	}
	for _, bad := range []PurchaseRequirement{
		{MemberLevels: []int{1, 1}}, {MemberLevels: []int{2}}, {MemberLevels: []int{-1}},
		{MemberLevels: []int{0}, LevelLimits: []LevelLimit{r}},
		{LevelLimits: []LevelLimit{r, r}},
		{LevelLimits: []LevelLimit{{Level: 0, RuleID: id, Limit: "0"}}},
		{LevelLimits: []LevelLimit{{Level: 2, RuleID: id, Limit: "10"}}},
		{LevelLimits: []LevelLimit{{Level: 0, RuleID: "unknown", Limit: "10"}}},
	} {
		p.PurchaseRequirement = bad
		if _, err := f.svc.ValidatePlan(f.ctx, p); err == nil {
			t.Fatalf("accepted invalid %+v", bad)
		}
	}
	modified := append([]Rule(nil), p.Rules...)
	modified[0].ID = "new"
	for _, patch := range []PlanPatch{{Stackable: ptr(false)}, {Rules: &modified}, {Hidden: ptr(true)}} {
		patch.Version = plan.Version
		if _, err := f.svc.UpdatePlan(f.ctx, f.user(identity.RoleSystemAdmin), plan.ID, patch, RequestMeta{}); err == nil {
			t.Fatalf("patch orphaned existing level settings: %+v", patch)
		}
	}
}
