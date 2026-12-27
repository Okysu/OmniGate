package app_test

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"
)

func TestPersonalModelRoutes(t *testing.T) {
	e := setupGateway(t)
	base := e.h.srv.URL
	light, strong := newFakeUpstream(t), newFakeUpstream(t)
	for name, up := range map[string]*fakeUpstream{"light": light, "strong": strong} {
		e.platformChannel(map[string]any{"name": name, "type": "openai", "scope": "global", "baseUrl": up.srv.URL + "/v1", "models": models(name)})
		e.mustDo(e.admin, "POST", "/api/admin/prices", map[string]any{"kind": "sell", "model": name, "inputPerM": "1", "outputPerM": "2"}, 201)
	}
	e.channel(e.admin, map[string]any{"name": "own", "type": "openai", "baseUrl": light.srv.URL + "/v1", "models": models("priv")})
	_, key := e.key(e.admin, map[string]any{"name": "k"})
	_, other := e.key(e.carol, map[string]any{"name": "k"})
	_, limited := e.key(e.admin, map[string]any{"name": "limited", "policy": map[string]any{"allowedModels": []string{"light"}}})
	_, aliasOnly := e.key(e.admin, map[string]any{"name": "alias only", "policy": map[string]any{"allowedModels": []string{"auto"}}})
	const own = "/api/model-routes"
	const admin = "/api/admin/model-routes"
	cfg := func(version int, alias, model string) map[string]any {
		return map[string]any{"version": version, "routes": []map[string]any{{"alias": alias, "primary": model, "mode": "priority", "enabled": true}}}
	}
	e.mustDo(e.carol, "PUT", admin, cfg(0, "auto", "light"), 403)
	e.mustDo(e.admin, "PUT", admin, cfg(0, "auto", "priv"), 422)
	e.mustDo(e.admin, "PUT", admin, cfg(0, "auto", "light"), 200)
	e.mustDo(e.carol, "PUT", own, cfg(0, "myroute", "priv"), 422)
	e.mustDo(e.admin, "PUT", own, cfg(0, "light", "strong"), 422)
	e.mustDo(e.admin, "PUT", own, cfg(0, "fastmodel", "auto"), 422)
	routes := []map[string]any{}
	for alias, mode := range map[string]string{"auto": "sticky", "code": "upgrade", "each": "dynamic"} {
		routes = append(routes, map[string]any{"alias": alias, "primary": "light", "advanced": "strong", "mode": mode, "enabled": true, "thresholdKiB": 1})
	}
	routes = append(routes, map[string]any{"alias": "fastmodel", "primary": "strong", "advanced": "light", "allowAlternate": true, "mode": "priority", "enabled": true})
	doc := map[string]any{"version": 0, "routes": routes}
	e.mustDo(e.admin, "PUT", own, doc, 200)
	e.mustDo(e.admin, "PUT", own, doc, 409)
	state := e.mustDo(e.carol, "GET", own, nil, 200)
	if len(state["personal"].(map[string]any)["routes"].([]any)) != 0 || len(state["platform"].(map[string]any)["routes"].([]any)) != 1 {
		t.Fatalf("wrong scopes: %v", state)
	}
	call := func(k, alias, session string, big bool, expected int, want string) {
		t.Helper()
		tail := ""
		if big {
			tail = `,{"role":"user","content":"` + strings.Repeat("a", 1100) + `"}`
		}
		body := fmt.Sprintf(`{"model":%q,"messages":[{"role":"user","content":%q}%s]}`, alias, session, tail)
		resp := gwPost(t, context.Background(), base, "/v1/chat/completions", k, body)
		code, _, raw := readBody(resp)
		if code != expected || want != "" && resp.Header.Get("X-OmniGate-Model") != want {
			t.Fatalf("%s = %d %s %s", alias, code, resp.Header.Get("X-OmniGate-Model"), raw)
		}
	}
	hidden := cfg(1, "auto", "light")
	hidden["routes"].([]map[string]any)[0]["enabled"] = false
	e.mustDo(e.admin, "PUT", admin, hidden, 200)
	public := e.mustDo(e.carol, "GET", own, nil, 200)
	if len(public["platform"].(map[string]any)["routes"].([]any)) != 0 {
		t.Fatal("disabled platform template exposed")
	}
	call(other, "auto", "a", false, 404, "")
	e.mustDo(e.carol, "PUT", own, cfg(0, "auto", "strong"), 200)
	call(other, "auto", "a", false, 200, "strong")
	call(key, "auto", "a", false, 200, "light")
	call(key, "auto", "a", true, 200, "light")
	call(key, "auto", "b", true, 200, "strong")
	call(key, "auto", "b", false, 200, "strong")
	call(key, "code", "a", false, 200, "light")
	call(key, "code", "a", true, 200, "strong")
	call(key, "code", "a", false, 200, "strong")
	call(key, "each", "a", true, 200, "strong")
	call(key, "each", "a", false, 200, "light")
	call(limited, "auto", "b", false, 200, "light")
	call(limited, "auto", "c", true, 403, "")
	call(limited, "fastmodel", "b", false, 200, "light")
	call(aliasOnly, "auto", "a", false, 403, "")
	if light.hits.Load() != 6 || strong.hits.Load() != 6 {
		t.Fatalf("upstreams: light %d strong %d", light.hits.Load(), strong.hits.Load())
	}
	// The rejected large turn did not pin "strong" in this key's session.
	call(limited, "auto", "c", false, 200, "light")
	// Counting is read-only and must not pin the model for the first paid turn.
	msg := func(path string, big bool, target string) {
		t.Helper()
		tail := ""
		if big {
			tail = `,{"role":"user","content":"` + strings.Repeat("z", 1100) + `"}`
		}
		body := fmt.Sprintf(`{"model":"auto","max_tokens":20,"messages":[{"role":"user","content":"token count only"}%s]}`, tail)
		resp := gwPost(t, context.Background(), base, path, key, body)
		if code, _, raw := readBody(resp); code != 200 || resp.Header.Get("X-OmniGate-Model") != target {
			t.Fatalf("%s: %d %s %s", path, code, resp.Header.Get("X-OmniGate-Model"), raw)
		}
	}
	msg("/v1/messages/count_tokens", true, "strong")
	msg("/v1/messages", false, "light")
	for _, tc := range []struct {
		k      string
		listed bool
	}{{key, true}, {limited, true}, {aliasOnly, false}} {
		req, _ := http.NewRequest("GET", base+"/v1/models", nil)
		req.Header.Set("Authorization", "Bearer "+tc.k)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		code, _, raw := readBody(resp)
		if code != 200 || strings.Contains(raw, `"auto"`) != tc.listed {
			t.Fatalf("models = %d %s", code, raw)
		}
	}
	if err := e.app.FlushLogs(context.Background()); err != nil {
		t.Fatal(err)
	}
	logs := e.mustDo(e.admin, "GET", "/api/logs?pageSize=10&model=code&status=success", nil, 200)
	rows := logs["items"].([]any)
	if len(rows) != 3 {
		t.Fatalf("alias logs = %v", logs)
	}
	for _, row := range rows {
		v := row.(map[string]any)
		if v["charge"] != "0.000014" || v["servedModel"] == "code" || v["servedModel"] == nil {
			t.Fatalf("actual model wallet charge = %v", v)
		}
	}
	e.mustDo(e.admin, "PUT", own, map[string]any{"version": 1, "routes": []any{}}, 200)
	call(key, "auto", "a", false, 404, "")
	call(other, "auto", "a", false, 200, "strong")
}

func TestModelRouteSubscription(t *testing.T) {
	e := setupGateway(t)
	up := newFakeUpstream(t)
	e.platformChannel(map[string]any{"name": "test", "type": "openai", "baseUrl": up.srv.URL + "/v1", "models": models("m1")})
	e.mustDo(e.admin, "POST", "/api/admin/prices", map[string]any{"kind": "sell", "model": "m1", "inputPerM": "1", "outputPerM": "2"}, 201)
	plan := e.mustDo(e.admin, "POST", "/api/admin/billing/plans", map[string]any{"name": "model route test", "duration": "30d", "models": []string{"m1"}, "rules": []map[string]any{{"id": "5h", "label": "5h", "meter": "requests", "window": map[string]any{"kind": "session", "duration": "5h"}, "limit": "1"}}}, 201)
	e.mustDo(e.admin, "POST", "/api/admin/billing/subscriptions", map[string]any{"userId": e.userID(e.admin), "planId": plan["id"], "periods": 1}, 201)
	e.mustDo(e.admin, "PUT", "/api/model-routes", map[string]any{"version": 0, "routes": []map[string]any{{"alias": "auto", "primary": "m1", "mode": "priority", "enabled": true}}}, 200)
	_, key := e.key(e.admin, map[string]any{"name": "k"})
	for _, want := range []int{200, 429} {
		resp := gwPost(t, context.Background(), e.h.srv.URL, "/v1/responses", key, `{"model":"auto","input":"hello","stream":true}`)
		if code, _, raw := readBody(resp); code != want {
			t.Fatalf("got %d: %s", code, raw)
		}
		if err := e.app.FlushLogs(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	logs := e.mustDo(e.admin, "GET", "/api/logs?model=auto&status=success", nil, 200)
	v := logs["items"].([]any)[0].(map[string]any)
	if v["charge"] != "0" || v["quotaCharge"] == "0" || v["servedModel"] != "m1" || v["subscriptionId"] == nil {
		t.Fatalf("actual model subscription = %v", v)
	}
}
