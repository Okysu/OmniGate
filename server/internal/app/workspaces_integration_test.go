package app_test

import (
	"net/http"
	"net/url"
	"reflect"
	"testing"
)

func TestPersonalWorkspaceAccess(t *testing.T) {
	e, bob := setupTiers(t)
	carol := e.carol
	carolID, bobID := e.userID(carol), e.userID(bob)
	adminID := e.userID(e.admin)
	e.credit(carolID, "11")
	e.credit(bobID, "7")
	_, modelKey := e.key(carol, map[string]any{"name": "existing"})
	plan := e.mustDo(e.admin, "POST", "/api/admin/billing/plans", map[string]any{"name": "personal quota", "duration": "30d", "models": []string{"m1"}, "rules": []map[string]any{{"id": "week", "meter": "requests", "limit": "10", "window": map[string]any{"kind": "session", "duration": "7d"}}}}, 201)
	e.mustDo(e.admin, "POST", "/api/admin/billing/subscriptions", map[string]any{"userId": carolID, "planId": plan["id"], "periods": 1}, 201)
	_, before := carol.do("GET", "/v1/account", nil, "Authorization", "Bearer "+modelKey)
	const base = "/api/me/workspaces"
	const keys = base + "/query-keys"
	const report = "/v1/workspaces/account"

	e.mustDo(carol, "POST", base+"/switch", map[string]any{"workspaceId": bobID}, 403)
	e.mustDo(carol, "POST", keys, map[string]any{"name": "denied", "workspaceIds": []string{carolID, bobID}}, 403)
	start := func() string {
		return e.mustDo(carol, "POST", "/api/auth/link/start", map[string]any{"source": "github", "target": "github"}, 200)["url"].(string)
	}
	callback := func(code, redirect string) string {
		t.Helper()
		u, err := url.Parse(redirect)
		if err != nil {
			t.Fatal(err)
		}
		resp, _ := carol.do("GET", "/api/auth/github/callback?code="+code+"&state="+url.QueryEscape(u.Query().Get("state")), nil)
		if resp.StatusCode != 302 {
			t.Fatalf("link callback = %d", resp.StatusCode)
		}
		return resp.Header.Get("Location")
	}
	if loc := callback("bob", start()); loc != "/console/settings/profile?link=mismatch" {
		t.Fatal(loc)
	}
	e.mustDo(carol, "POST", "/api/auth/link/confirm", nil, 403)
	link := func(target string) {
		t.Helper()
		loc := callback(target, callback("carol", start()))
		if loc != "/console/settings/profile?link=confirm" {
			t.Fatal(loc)
		}
		e.mustDo(carol, "GET", "/api/auth/link/pending", nil, 200)
		e.mustDo(carol, "POST", "/api/auth/link/confirm", nil, 204)
	}
	preLinkDevice := e.h.newClient()
	origin, err := url.Parse(e.h.srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	preLinkDevice.c.Jar.SetCookies(origin, carol.c.Jar.Cookies(origin))
	link("bob")
	e.mustDo(preLinkDevice, "GET", "/api/me", nil, 401)
	e.mustDo(bob, "GET", "/api/me", nil, 401)
	summary := e.mustDo(carol, "GET", base, nil, 200)
	if len(summary["workspaces"].([]any)) != 2 {
		t.Fatalf("workspace summary = %v", summary)
	}
	if summary["availableByCurrency"].(map[string]any)["USD"] != "18" {
		t.Fatalf("wallet total = %v", summary)
	}
	link("dave") // unregistered external identity attaches without creating another wallet
	fresh := e.h.newClient()
	fresh.login("dave")
	if id := e.userID(fresh); id != carolID {
		t.Fatalf("attached identity opened %s", id)
	}
	e.mustDo(carol, "PUT", base+"/name", map[string]string{"name": "Personal"}, 204)
	multi := e.mustDo(carol, "POST", keys, map[string]any{"name": "all", "workspaceIds": []string{carolID, bobID}}, 201)
	single := e.mustDo(carol, "POST", keys, map[string]any{"name": "one", "workspaceIds": []string{carolID}}, 201)
	probe := func(path, token string, want int) map[string]any {
		t.Helper()
		resp, body := e.h.newClient().do("GET", path, nil, "Authorization", "Bearer "+token)
		if resp.StatusCode != want {
			t.Fatalf("%s = %d, want %d (%v)", path, resp.StatusCode, want, body)
		}
		return body
	}
	token := multi["token"].(string)
	if len(probe(report, token, 200)["workspaces"].([]any)) != 2 {
		t.Fatal("missing granted workspace")
	}
	probe(report+"?workspace_id="+bobID, token, 200)
	probe(report+"?workspace_id="+adminID, token, 403)
	probe(report+"?workspace_id="+bobID, single["token"].(string), 403)
	probe(report, modelKey, 401)
	probe("/v1/account?workspace_id="+bobID, modelKey, 403)
	after := probe("/v1/account", modelKey, 200)
	if len(before["subscriptions"].([]any)) != 1 || !reflect.DeepEqual(before["subscriptions"], after["subscriptions"]) || !reflect.DeepEqual(before["wallet"], after["wallet"]) {
		t.Fatal("binding changed original model key billing")
	}
	if code, _, _ := readBody(gwPost(t, t.Context(), e.h.srv.URL, "/v1/chat/completions", token, chatBody)); code != http.StatusUnauthorized {
		t.Fatalf("query key inference = %d", code)
	}
	e.mustDo(carol, "DELETE", keys+"/"+multi["id"].(string), nil, 204)
	probe(report, token, 401)
	e.mustDo(carol, "POST", base+"/switch", map[string]any{"workspaceId": bobID}, 204)
	if id := e.userID(carol); id != bobID {
		t.Fatal("switch failed")
	}
	resp, _ := carol.do("PUT", base+"/name", map[string]string{"name": "stale"}, "X-Workspace-ID", carolID)
	if resp.StatusCode != 409 {
		t.Fatalf("stale tab update = %d", resp.StatusCode)
	}
	if _, err := e.pool.Exec(t.Context(), `UPDATE users SET status='disabled' WHERE id=$1`, bobID); err != nil {
		t.Fatal(err)
	}
	e.mustDo(fresh, "GET", "/api/me", nil, 401)
	probe(report, single["token"].(string), 401)
}
