package app_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"omnigate/internal/money"
	"omnigate/internal/routing"
)

func TestModelWorkflowGateway(t *testing.T) {
	e := setupGateway(t)
	var classifierHits atomic.Int32
	judge := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		classifierHits.Add(1)
		raw, _ := io.ReadAll(r.Body)
		s := string(raw)
		if strings.Contains(s, "NEVER_SEND") || r.Header.Get("X-OmniGate-Session") != "" || !strings.Contains(s, "分类数组") {
			t.Errorf("unexpected classifier payload %s", raw)
		}
		answer := `{"choice":2}`
		switch {
		case strings.Contains(s, "INVALID"):
			answer = `{"model":"other"}`
		case strings.Contains(s, "ERROR"):
			http.Error(w, "reject", 400)
			return
		case strings.Contains(s, "second judge"):
			answer = `{"choice":1}`
		}
		w.Header().Set("Content-Type", "application/json")
		json.NewEncoder(w).Encode(map[string]any{"id": "chatcmpl-classification", "object": "chat.completion", "model": "up-judge", "choices": []any{map[string]any{"index": 0, "message": map[string]any{"role": "assistant", "content": answer}, "finish_reason": "stop"}}, "usage": map[string]any{"prompt_tokens": 20, "completion_tokens": 3, "total_tokens": 23}})
	}))
	t.Cleanup(judge.Close)
	final := newFakeUpstream(t)
	for _, name := range []string{"judge", "light", "strong", "mid"} {
		url, price := final.srv.URL, "1"
		if name == "judge" {
			url, price = judge.URL, "3"
		}
		e.platformChannel(map[string]any{"name": name, "type": "openai", "scope": "global", "baseUrl": url + "/v1", "models": models(name)})
		e.mustDo(e.admin, "POST", "/api/admin/prices", map[string]any{"kind": "sell", "model": name, "inputPerM": price, "outputPerM": "2"}, 201)
	}
	e.enforceBilling()
	e.credit(e.userID(e.admin), "10")
	_, key := e.key(e.admin, map[string]any{"name": "paid"})
	_, restricted := e.key(e.admin, map[string]any{"name": "only light", "policy": map[string]any{"allowedModels": []string{"light"}}})
	flow := &routing.ModelWorkflow{Entry: "start", Policy: "sticky", Nodes: []routing.WorkflowNode{
		{ID: "start", Name: "start", Kind: "condition", Branches: []routing.WorkflowBranch{{Match: "contains", Value: "simple", To: "light"}}, Fallback: "difficulty"},
		{ID: "difficulty", Name: "difficulty", Kind: "classifier", Model: "judge", Branches: []routing.WorkflowBranch{{Label: "easy", To: "light"}, {Label: "hard", To: "check"}, {Label: "medium", To: "mid"}}, Fallback: "mid"},
		{ID: "check", Name: "check", Kind: "condition", Branches: []routing.WorkflowBranch{{Match: "contains", Value: "chain", To: "second"}}, Fallback: "strong"},
		{ID: "second", Name: "second", Kind: "classifier", Model: "judge", Branches: []routing.WorkflowBranch{{Label: "second judge", To: "mid"}}, Fallback: "light"},
		{ID: "mid", Name: "middle", Kind: "model", Model: "mid"},
		{ID: "strong", Name: "strong", Kind: "model", Model: "strong"},
		{ID: "light", Name: "light", Kind: "model", Model: "light"},
	}}
	route := routing.ModelRoute{Alias: "auto", Enabled: true, Mode: "workflow", Workflow: flow}
	save := func(version int) {
		e.mustDo(e.admin, "PUT", "/api/model-routes", routing.ModelRoutes{Version: version, Routes: []routing.ModelRoute{route}}, 200)
	}
	save(0)
	wallet := func() money.Amount {
		t.Helper()
		if err := e.app.FlushLogs(context.Background()); err != nil {
			t.Fatal(err)
		}
		return money.MustParse(e.mustDo(e.admin, "GET", "/api/billing/wallet", nil, 200)["balance"].(string))
	}
	call := func(k, session, msg string, want int, target, path string) string {
		t.Helper()
		body := `{"model":"auto","messages":[{"role":"system","content":"NEVER_SEND"},{"role":"user","content":"` + msg + `"}]}`
		req, _ := http.NewRequest("POST", e.h.srv.URL+"/v1/chat/completions", strings.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+k)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("X-OmniGate-Session", session)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		code, _, raw := readBody(resp)
		if code != want || resp.Header.Get("X-OmniGate-Model") != target || resp.Header.Get("X-OmniGate-Path") != path {
			t.Fatalf("%s: %d %s %v", msg, code, raw, resp.Header)
		}
		return resp.Header.Get("X-OmniGate-Decisions")
	}
	before := wallet()
	call(restricted, "a", "hard", 403, "", "")
	count := gwPost(t, context.Background(), e.h.srv.URL, "/v1/messages/count_tokens", key, `{"model":"auto","messages":[{"role":"user","content":"hard"}]}`)
	if code, _, _ := readBody(count); code != 400 || classifierHits.Load() != 0 {
		t.Fatal("unauthorized/probe invoked judge")
	}
	decision := call(key, "a", "difficult", 200, "strong", "start,difficulty,check,strong")
	if delta := before - wallet(); delta != money.MustParse("0.000080") {
		t.Fatalf("expected separate classifier + execution debit, got %v", delta)
	}
	logs := e.mustDo(e.admin, "GET", "/api/logs?model=judge&status=success", nil, 200)
	row := logs["items"].([]any)[0].(map[string]any)
	if row["requestId"] != decision || decision == "" || row["charge"] != "0.000066" || !strings.HasPrefix(row["path"].(string), "/internal/model-routes/classify/") {
		t.Fatalf("classifier log: %v", row)
	}
	if call(key, "a", "simple", 200, "strong", "strong") != "" {
		t.Fatal("stickiness did not skip classifier")
	}
	call(key, "b", "simple", 200, "light", "start,light")
	if classifierHits.Load() != 1 {
		t.Fatal("local condition or sticky hit called classifier")
	}
	call(key, "c", "INVALID", 200, "mid", "start,difficulty,mid")
	before = wallet()
	steps := call(key, "d", "chain", 200, "mid", "start,difficulty,check,second,mid")
	if len(strings.Split(steps, ",")) != 2 || before-wallet() != money.MustParse("0.000146") {
		t.Fatalf("unexpected chained billing %s", steps)
	}
	before = wallet()
	call(key, "e", "ERROR", 400, "", "start,difficulty")
	if wallet() != before || final.hits.Load() != 5 {
		t.Fatal("failed judge must not charge or execute")
	}
	// A regular agent can only supply model and message history. The second
	// turn would take the local "simple" path if its first model were lost.
	before = wallet()
	initialHits := classifierHits.Load()
	for i, extra := range []string{"", `,{"role":"assistant","content":"ok"},{"role":"user","content":"simple"}`} {
		resp := gwPost(t, context.Background(), e.h.srv.URL, "/v1/chat/completions", key,
			`{"model":"auto","messages":[{"role":"user","content":"headerless task"}`+extra+`]}`)
		code, _, _ := readBody(resp)
		if code != 200 || resp.Header.Get("X-OmniGate-Model") != "strong" || resp.Header.Get("X-OmniGate-Session-Source") != "history" || (resp.Header.Get("X-OmniGate-Decisions") == "") != (i == 1) {
			t.Fatalf("headerless agent turn %d: %d %v", i, code, resp.Header)
		}
	}
	if delta := before - wallet(); delta != money.MustParse("0.000094") || classifierHits.Load() != initialHits+1 {
		t.Fatalf("two turns should incur one judge and two execution charges, got %v", delta)
	}
	flow.Policy = "dynamic"
	save(1)
	call(key, "a", "difficult", 200, "strong", "start,difficulty,check,strong")
	call(key, "a", "simple", 200, "light", "start,light")

	// No race between the paid classification and the execution's quota check.
	plan := e.mustDo(e.admin, "POST", "/api/admin/billing/plans", map[string]any{"name": "workflow shared", "duration": "30d", "models": []string{"judge", "strong"}, "rules": []map[string]any{{"id": "5h", "label": "5h", "meter": "requests", "window": map[string]any{"kind": "session", "duration": "5h"}, "limit": "1"}}}, 201)
	e.mustDo(e.admin, "POST", "/api/admin/billing/subscriptions", map[string]any{"userId": e.userID(e.admin), "planId": plan["id"], "periods": 1}, 201)
	before = wallet()
	call(key, "f", "hard", 429, "strong", "start,difficulty,check,strong")
	if before != wallet() || final.hits.Load() != 9 {
		t.Fatal("execution bypassed spent quota")
	}
	call(key, "g", "hard", 429, "", "start,difficulty")
}
