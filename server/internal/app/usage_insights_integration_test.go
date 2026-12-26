package app_test

import (
	"context"
	"net/http"
	"testing"
)

// Exercise the production wiring and the actual gateway log format. Comparing
// plans and reading forecasts must leave both wallet and subscription intact.
func TestUsageInsightsAfterGatewayRequests(t *testing.T) {
	e := setupGateway(t)
	up := newFakeUpstream(t)
	e.platformChannel(map[string]any{"name": "platform", "type": "openai", "scope": "global", "baseUrl": up.srv.URL + "/v1", "models": models("c1")})
	e.price("c1")
	e.credit(e.userID(e.carol), "100")
	body := planBody("Weekly", "25", 10)
	body["rules"] = []map[string]any{{"id": "week", "meter": "charge", "window": map[string]any{"kind": "session", "duration": "7d"}, "limit": "100"}}
	plan := e.mustDo(e.admin, http.MethodPost, "/api/admin/billing/plans", body, 201)
	e.mustDo(e.carol, http.MethodPost, "/api/billing/purchase", map[string]any{"planId": plan["id"], "expectedPrice": "25"}, 200)
	_, key := e.key(e.carol, map[string]any{"name": "usage"})
	ctx := context.Background()
	for range 5 {
		code, _, resp := readBody(gwPost(t, ctx, e.h.srv.URL, "/v1/chat/completions", key, `{"model":"c1","messages":[{"role":"user","content":"hi"}]}`))
		if code != 200 {
			t.Fatalf("gateway %d %s", code, resp)
		}
	}
	if err := e.app.FlushLogs(ctx); err != nil {
		t.Fatal(err)
	}
	data := e.mustDo(e.carol, http.MethodGet, "/api/billing/purchase/insights", nil, 200)
	items := data["plans"].([]any)
	if len(items) != 1 {
		t.Fatalf("expected one plan, got %v", data)
	}
	item := items[0].(map[string]any)
	est, _ := item["tokenEstimates"].(map[string]any)
	if item["planId"] != plan["id"] || item["requests"] != float64(5) || est["week"] != float64(100) {
		t.Fatalf("unexpected replay %v", item)
	}
	view := e.mustDo(e.carol, http.MethodGet, "/api/billing/subscriptions?forecast=1", nil, 200)
	sub := view["items"].([]any)[0].(map[string]any)
	rule := sub["rules"].([]any)[0].(map[string]any)
	forecast, _ := rule["forecast"].(map[string]any)
	if rule["used"] != "60" || forecast["remainingTokens"] != float64(40) || forecast["rate"] != nil {
		t.Fatalf("unexpected fresh window %v", rule)
	}
	if options := e.mustDo(e.carol, http.MethodGet, "/api/billing/purchase/options", nil, 200); options["available"] != "75" {
		t.Fatalf("unexpected wallet balance %v", options["available"])
	}
}
