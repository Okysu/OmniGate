package app_test

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"omnigate/internal/gateway"
)

// agentUpstream records the request and answers with the calls a model would
// make to flattened agent tools.
type agentUpstream struct {
	srv  *httptest.Server
	last atomic.Value // string: "path body"
}

func newAgentUpstream(t *testing.T) *agentUpstream {
	u := &agentUpstream{}
	u.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		u.last.Store(r.URL.Path + " " + string(raw))
		var req struct{ Stream bool }
		_ = json.Unmarshal(raw, &req)
		const spawn, patch = `{"message":"go"}`, `{"input":"line 1\nline 2"}`
		w.Header().Set("Content-Type", "application/json")
		if strings.HasSuffix(r.URL.Path, "/responses") {
			fmt.Fprintf(w, `{"id":"r","object":"response","status":"completed","output":[{"type":"function_call","id":"fc_1","call_id":"1","name":"collaboration__spawn_agent","arguments":%q}],"usage":{"input_tokens":1,"output_tokens":1}}`, spawn)
			return
		}
		if strings.HasSuffix(r.URL.Path, "/messages") {
			fmt.Fprintf(w, `{"id":"m","type":"message","role":"assistant","content":[{"type":"tool_use","id":"1","name":"collaboration__spawn_agent","input":%s},{"type":"tool_use","id":"2","name":"apply_patch","input":%s}],"stop_reason":"tool_use","usage":{"input_tokens":3,"output_tokens":2}}`, spawn, patch)
			return
		}
		if !req.Stream {
			fmt.Fprintf(w, `{"id":"c","choices":[{"index":0,"message":{"role":"assistant","content":null,"tool_calls":[{"id":"1","type":"function","function":{"name":"collaboration__spawn_agent","arguments":%q}},{"id":"2","type":"function","function":{"name":"apply_patch","arguments":%q}}]},"finish_reason":"tool_calls"}],"usage":{"prompt_tokens":3,"completion_tokens":2}}`, spawn, patch)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		// Parallel calls can resume after a different call has started.
		sse(w, fmt.Sprintf(`{"choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"id":"1","type":"function","function":{"name":"collaboration__spawn_agent","arguments":%q}}]}}]}`, spawn[:8]))
		sse(w, `{"choices":[{"index":0,"delta":{"tool_calls":[{"index":1,"id":"2","type":"function","function":{"name":"apply_patch","arguments":""}}]}}]}`)
		sse(w, fmt.Sprintf(`{"choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"function":{"arguments":%q}}]}}]}`, spawn[8:]))
		for _, part := range []string{patch[:15], patch[15:]} {
			sse(w, fmt.Sprintf(`{"choices":[{"index":0,"delta":{"tool_calls":[{"index":1,"function":{"arguments":%q}}]}}]}`, part))
		}
		sse(w, `{"choices":[{"index":0,"delta":{},"finish_reason":"tool_calls"}]}`)
		sse(w, `{"choices":[],"usage":{"prompt_tokens":3,"completion_tokens":2}}`)
		sse(w, `[DONE]`)
	}))
	t.Cleanup(u.srv.Close)
	return u
}

func (u *agentUpstream) sent() string { s, _ := u.last.Swap("").(string); return s }

func codexTurn(model string, stream bool, tools string) string {
	return fmt.Sprintf(`{"model":%q,"stream":%t,"store":false,"client_metadata":{"x-codex-installation-id":"install-secret"},"input":[{"type":"message","role":"user","content":"hi"}],"tools":[{"type":"namespace","name":"collaboration","description":"Agents","tools":[{"type":"function","name":"spawn_agent","parameters":{"type":"object","properties":{"message":{"type":"string"}}}}]},{"type":"custom","name":"apply_patch","description":"Edit"}%s]}`, model, stream, tools)
}

func checkAgentCalls(t *testing.T, code int, raw string) {
	t.Helper()
	for _, want := range []string{`"namespace":"collaboration"`, `"name":"spawn_agent"`, `"arguments":"{\"message\":\"go\"}"`, `"custom_tool_call"`, `"input":"line 1\nline 2"`} {
		if code != 200 || !strings.Contains(raw, want) {
			t.Fatalf("%d, response lacks %s: %s", code, want, raw)
		}
	}
	if strings.Contains(raw, "collaboration__") {
		t.Fatalf("upstream name reached the client: %s", raw)
	}
}

func TestGatewayToolCompat(t *testing.T) {
	e := setupGateway(t)
	base := e.h.srv.URL
	up := newAgentUpstream(t)
	ch := func(name string, cfg map[string]any, model string) string {
		return e.channel(e.admin, map[string]any{"name": name, "type": "openai", "baseUrl": up.srv.URL + "/v1", "models": models(model), "config": cfg})
	}
	id := ch("chat", nil, "chat-m")
	ch("native", map[string]any{"supportsResponses": true}, "native-m")
	ch("flat", map[string]any{"supportsResponses": true, "toolCompat": map[string]any{"namespaces": "expand", "clientMetadata": "drop"}}, "flat-m")
	e.channel(e.admin, map[string]any{"name": "models", "type": "openai", "baseUrl": up.srv.URL + "/v1", "models": models("off-m", "drop-m"),
		"config": map[string]any{"toolCompat": map[string]any{"webSearch": "drop", "models": map[string]any{"off-m": map[string]any{"mode": "off"}, "unknown": map[string]any{"mode": "off"}}}}})
	_, strict := e.key(e.admin, map[string]any{"name": "strict"})
	_, lenient := e.key(e.admin, map[string]any{"name": "lenient", "policy": map[string]any{"compatMode": "lenient"}})
	post := func(key, body string) (int, string, http.Header) {
		t.Helper()
		resp := gwPost(t, t.Context(), base, "/v1/responses", key, body)
		code, _, raw := readBody(resp)
		return code, raw, resp.Header
	}

	// Strict keys: every conversion is lossless and undone in the response.
	for _, stream := range []bool{false, true} {
		code, raw, head := post(strict, codexTurn("chat-m", stream, ""))
		checkAgentCalls(t, code, raw)
		sent := up.sent()
		if !strings.Contains(sent, `"collaboration__spawn_agent"`) || strings.Contains(sent, "install-secret") || strings.Contains(sent, "namespace") {
			t.Fatalf("upstream got %s", sent)
		}
		want := "client_metadata,tools.custom(apply_patch),tools.namespace(collaboration:1)"
		if got := head.Get("X-OmniGate-Compat-Warnings"); got != want {
			t.Fatalf("header = %q", got)
		}
		if got := e.lastLog(e.admin, "model=chat-m")["compatWarnings"]; got != want {
			t.Fatalf("log = %v", got)
		}
	}

	// Web search: strict refuses, lenient drops, the channel may decide.
	search := `,{"type":"web_search"}`
	if code, raw, _ := post(strict, codexTurn("chat-m", false, search)); code != 400 || !strings.Contains(raw, "web_search") {
		t.Fatalf("strict search = %d %s", code, raw)
	}
	if code, _, head := post(lenient, codexTurn("chat-m", false, search)); code != 200 || !strings.Contains(head.Get("X-OmniGate-Compat-Warnings"), "tools[].type=web_search") {
		t.Fatalf("lenient search = %d %v", code, head)
	}
	if code, _, head := post(strict, codexTurn("drop-m", false, search)); code != 200 || !strings.Contains(head.Get("X-OmniGate-Compat-Warnings"), "tools.web_search(dropped:channel_policy)") {
		t.Fatalf("dropped search = %d %v", code, head)
	}
	if code, raw, _ := post(strict, codexTurn("off-m", false, "")); code != 400 || !strings.Contains(raw, "client_metadata") {
		t.Fatalf("adaptation off = %d %s", code, raw)
	}

	// Native Responses is passed through unless the channel asks otherwise.
	up.sent()
	if code, raw, _ := post(strict, codexTurn("native-m", false, search)); code != 200 || !strings.Contains(raw, "collaboration__spawn_agent") {
		t.Fatalf("native = %d %s", code, raw)
	}
	if got := up.sent(); got != "/v1/responses "+codexTurn("up-native-m", false, search) {
		t.Fatalf("native body changed: %s", got)
	}
	if code, raw, _ := post(strict, codexTurn("flat-m", false, "")); code != 200 || !strings.Contains(raw, `"namespace":"collaboration"`) {
		t.Fatalf("flat = %d %s", code, raw)
	}
	if got := up.sent(); !strings.Contains(got, "collaboration__spawn_agent") || !strings.Contains(got, `"custom"`) || strings.Contains(got, "install-secret") {
		t.Fatalf("flat body = %s", got)
	}

	// Settings: stored without automatic values and unknown models.
	c := e.mustDo(e.admin, "GET", "/api/channels/"+id, nil, 200)
	patch := func(tc map[string]any, want int) map[string]any {
		t.Helper()
		out := e.mustDo(e.admin, "PATCH", "/api/channels/"+id, map[string]any{"version": c["version"], "config": map[string]any{"toolCompat": tc}}, want)
		if want == 200 {
			c = out
		}
		return out
	}
	patch(map[string]any{"webSearch": "gateway"}, 422)
	patch(map[string]any{"unknown": "x"}, 422)
	patch(map[string]any{"models": map[string]any{"chat-m": map[string]any{"mode": "?"}}}, 422)
	if cfg := patch(map[string]any{"namespaces": "auto", "models": map[string]any{"gone": map[string]any{"mode": "off"}}}, 200)["config"].(map[string]any); cfg["toolCompat"] != nil {
		t.Fatalf("config = %v", cfg)
	}
	cfg := patch(map[string]any{"webSearch": "drop", "models": map[string]any{"chat-m": map[string]any{"webSearch": "auto"}}}, 200)["config"].(map[string]any)
	if b, _ := json.Marshal(cfg["toolCompat"]); string(b) != `{"models":{"chat-m":{"webSearch":"auto"}},"webSearch":"drop"}` {
		t.Fatalf("config = %s", b)
	}
}

func TestEdgeToolCompat(t *testing.T) {
	e := setupLimits(t)
	up := newAgentUpstream(t)
	secret := strings.Repeat("s", 32)
	add := func(model string, cfg map[string]any) {
		e.channel(e.admin, map[string]any{"name": model, "type": "openai", "baseUrl": up.srv.URL + "/v1", "scope": "global", "models": models(model), "config": cfg})
	}
	add("agent", nil)
	add("search", map[string]any{"toolCompat": map[string]any{"webSearch": "drop"}})
	// autoCacheControl makes Master prepare the body; the worker still has to
	// restore the calls.
	e.channel(e.admin, map[string]any{"name": "prepared", "type": "anthropic", "baseUrl": up.srv.URL, "scope": "global", "models": models("prepared"), "config": map[string]any{"autoCacheControl": true}})
	master := httptest.NewTLSServer(e.app.Handler())
	defer master.Close()
	e.mustDo(e.admin, "POST", "/api/admin/edges", map[string]any{"id": "sh", "secret": secret, "enabled": true, "baseUrl": "https://127.0.0.1:48111/v1", "version": 0}, 200)
	handler, err := gateway.NewEdgeHandler(master.URL, "sh", secret, master.Client().Transport, http.DefaultTransport)
	if err != nil {
		t.Fatal(err)
	}
	if err := handler.StartOutbox(t.Context(), t.TempDir()); err != nil {
		t.Fatal(err)
	}
	edge := httptest.NewServer(handler)
	defer edge.Close()
	_, key := e.key(e.admin, map[string]any{"name": "edge-tools"})
	for _, c := range []struct {
		model, tools, warning string
		stream                bool
	}{
		{"agent", "", "tools.namespace(collaboration:1)", false},
		{"agent", "", "tools.namespace(collaboration:1)", true},
		{"prepared", "", "tools.custom(apply_patch)", false},
		{"search", `,{"type":"web_search"}`, "tools.web_search(dropped:channel_policy)", true},
	} {
		body := codexTurn(c.model, c.stream, c.tools)
		if c.model == "search" {
			body = strings.Replace(body, `"input":[`, `"input":[{"type":"additional_tools","tools":[{"type":"web_search_preview"}]},{"type":"web_search_call","id":"ws_1","status":"completed"},`, 1)
		}
		code, _, raw := readBody(gwPost(t, t.Context(), edge.URL, "/v1/responses", key, body))
		checkAgentCalls(t, code, raw)
		if sent := up.sent(); strings.Contains(sent, "web_search") {
			t.Errorf("hosted search sent upstream: %s", sent)
		}
		log := e.lastLog(e.admin, "model="+c.model)
		if w, _ := log["compatWarnings"].(string); !strings.Contains(w, c.warning) {
			t.Errorf("%s warnings = %q", c.model, w)
		}
		if n := log["fallbackPath"].([]any)[0].(map[string]any)["executionNode"]; n != "sh" {
			t.Errorf("%s ran on %v", c.model, n)
		}
	}
}
