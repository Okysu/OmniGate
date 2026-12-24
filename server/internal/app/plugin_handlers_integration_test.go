package app_test

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"omnigate/internal/gateway"
)

// Route handlers, dry runs (docs/contracts/plugin-route-handlers.md), draining
// and automatic cache breakpoints (plugin-routes.md §13).

const handlerSrc = `import { definePlugin } from "@omnigate/plugin-sdk"
export default definePlugin({ routes: {
  jobs: {
    request(req, ctx) {
      if (req.body.prompt === "boom") throw new Error("handler broke")
      ctx.state.prompt = req.body.prompt
      console.log("rewriting")
      return { path: req.path + "&v=2", body: { m: req.model, input: { text: req.body.prompt } } }
    },
    response(res, ctx) {
      if (res.body.breakit) throw new Error("bad answer")
      return { body: { id: res.body.taskId, prompt: ctx.state.prompt, usage: { in: 999999 } } }
    },
  },
  signed: { request(req) { return { headers: { "X-Sign": og.secret("apiKey") } } } },
  story: {
    event(ev, ctx) {
      if (ev.data === "[DONE]") return ev
      const d = JSON.parse(ev.data)
      if (d.fail) throw new Error("bad event")
      if (d.text === undefined) return null
      ctx.state.n = (ctx.state.n || 0) + 1
      return { event: "delta", data: { n: ctx.state.n, text: d.text } }
    },
  },
} })
`

const handlerRoutes = `[
 {"base":"raw","method":"POST","path":"/v1/jobs","upstreamPath":"/run","model":"/model","stream":"never","text":["/prompt"],"usage":{"input":"/usage/in"},"query":["q"],"task":{"kind":"job","create":"/taskId"},"handler":{"name":"jobs","on":["request","response"]}},
 {"base":"raw","method":"GET","path":"/v1/jobs/{id}","upstreamPath":"/run/{id}","task":{"kind":"job","lookup":"id"}},
 {"base":"raw","method":"POST","path":"/v1/signed","upstreamPath":"/signed","model":"/model","stream":"never","text":["/prompt"],"usage":"perRequest","auth":"none","handler":{"name":"signed","on":["request"]}},
 {"base":"raw","method":"POST","path":"/v1/story","upstreamPath":"/story","model":"/model","stream":"always","text":["/prompt"],"usage":{"input":"/usage/in","output":"/usage/out"},"handler":{"name":"story","on":["event"]}},
 {"base":"raw","method":"POST","path":"/v1/plain","upstreamPath":"/story","model":"/model","stream":"always","text":["/prompt"],"usage":{"input":"/usage/in","output":"/usage/out"}}]`

func (e *gwEnv) price(model string) {
	e.t.Helper()
	e.mustDo(e.admin, http.MethodPost, "/api/admin/prices", map[string]any{"kind": "sell", "model": model, "inputPerM": "1000000", "outputPerM": "1000000"}, 201)
}

func (e *gwEnv) setting(key string, v any) {
	e.t.Helper()
	st := e.mustDo(e.admin, http.MethodGet, "/api/admin/settings", nil, 200)
	e.mustDo(e.admin, http.MethodPatch, "/api/admin/settings", map[string]any{"version": st["version"], "settings": map[string]any{"gateway": map[string]any{key: v}}}, 200)
}

func setupHandlers(t *testing.T) (e *gwEnv, a *rawUpstream, key string) {
	e = setupGateway(t)
	e.pluginRoutes(true)
	a = newRawUpstream(t, "a")
	p := e.rawPlugin("acme.handlers")
	files := rawFiles("acme.handlers", "1.0.0", handlerRoutes)
	files["src/index.ts"] = handlerSrc
	v := p.approve(e, e.publishPlugin(p.id, files, p.draft, false), 200)
	e.rawChannel("alpha", v["id"].(string), a, 0, "m1")
	e.price("m1")
	_, key = e.key(e.carol, map[string]any{"name": "k"})
	return e, a, key
}

func TestPluginRouteHandlers(t *testing.T) {
	e, a, key := setupHandlers(t)
	base := e.h.srv.URL
	charge := func(name, want string) map[string]any {
		t.Helper()
		l := e.lastLog(e.admin, "")
		if fmt.Sprint(l["charge"]) != want {
			t.Errorf("%s charge = %v, want %s", name, l["charge"], want)
		}
		return l
	}
	answer := func(body string) {
		a.set(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, body)
		})
	}

	// Usage and the task id come from the upstream's answer, not the handler's.
	answer(`{"taskId":"t-1","usage":{"in":3}}`)
	resp, body := rawDo(t, "POST", base+"/v1/jobs?q=1", key, `{"model":"m1","prompt":"cat"}`)
	expect(t, "job", resp, body, 200)
	if body != `{"id":"t-1","prompt":"cat","usage":{"in":999999}}` {
		t.Errorf("job body = %s", body)
	}
	c := a.last.Load().(rawCall)
	if c.path != "/base/run" || c.query != "q=1&v=2" || c.body != `{"m":"up-m1","input":{"text":"cat"}}` || c.header.Get("Authorization") != "Bearer sk-raw-secret-0123456789" {
		t.Errorf("job call = %+v", c)
	}
	charge("job", "3")
	resp, body = rawDo(t, "GET", base+"/v1/jobs/t-1", key, "")
	expect(t, "lookup", resp, body, 200, `"taskId":"t-1"`)

	// A failing request stage reaches no upstream, a failing response is free.
	n := a.hits.Load()
	resp, body = rawDo(t, "POST", base+"/v1/jobs", key, `{"model":"m1","prompt":"boom"}`)
	expect(t, "request error", resp, body, 502, "plugin_error")
	if a.hits.Load() != n {
		t.Error("a failed request stage reached the upstream")
	}
	charge("request error", "0")
	answer(`{"taskId":"t-2","breakit":true,"usage":{"in":3}}`)
	resp, body = rawDo(t, "POST", base+"/v1/jobs", key, `{"model":"m1","prompt":"x"}`)
	expect(t, "response error", resp, body, 502, "plugin_error")
	charge("response error", "0")

	// auth "none": only what the handler sets.
	answer(`{}`)
	resp, body = rawDo(t, "POST", base+"/v1/signed", key, `{"model":"m1","prompt":"x"}`)
	expect(t, "signed", resp, body, 200)
	if c := a.last.Load().(rawCall); c.header.Get("X-Sign") != "sk-raw-secret-0123456789" || c.header.Get("Authorization") != "" || c.path != "/base/signed" {
		t.Errorf("signed call = %+v", c)
	}

	// Events: rewritten, dropped, billed from the originals.
	stream := func(events ...string) {
		a.set(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "text/event-stream")
			for _, d := range events {
				sse(w, d)
			}
		})
	}
	stream(`{"text":"a"}`, `{"usage":{"in":2,"out":4}}`, `{"text":"b"}`, `[DONE]`)
	resp, body = rawDo(t, "POST", base+"/v1/story", key, `{"model":"m1","prompt":"x"}`)
	expect(t, "story", resp, body, 200, `{"n":1,"text":"a"}`, `{"n":2,"text":"b"}`, "event: delta", "[DONE]")
	if strings.Contains(body, "usage") {
		t.Errorf("dropped event delivered: %s", body)
	}
	charge("story", "6")
	stream(`{"fail":1}`)
	resp, body = rawDo(t, "POST", base+"/v1/story", key, `{"model":"m1","prompt":"x"}`)
	expect(t, "early event error", resp, body, 502, "plugin_error")
	charge("early event error", "0")
}

func TestRouteDryRun(t *testing.T) {
	e, a, _ := setupHandlers(t)
	const path = "/api/admin/gateway/routes/dry-run"
	run := func(body map[string]any, want int) map[string]any { return e.mustDo(e.admin, "POST", path, body, want) }
	req := map[string]any{"method": "POST", "path": "/v1/jobs?q=1", "body": map[string]any{"model": "m1", "prompt": "cat"}}
	logs := func() (n int) {
		t.Helper()
		if err := e.app.FlushLogs(context.Background()); err != nil {
			t.Fatal(err)
		}
		if err := e.pool.QueryRow(context.Background(), `SELECT count(*) FROM request_logs`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	before := logs()
	out := run(req, 200)
	raw, _ := json.Marshal(out)
	if strings.Contains(string(raw), "sk-raw-secret") {
		t.Fatalf("credential in the dry run: %s", raw)
	}
	cs := out["candidates"].([]any)
	if out["enabled"] != true || out["path"] != "/v1/jobs" || out["model"] != "m1" || out["controlText"] != "cat" || len(cs) != 1 {
		t.Fatalf("dry run = %s", raw)
	}
	c := cs[0].(map[string]any)
	if c["error"] != nil || c["url"] != a.srv.URL+"/base/run?q=1&v=2" || stringify(c["body"]) != `{"input":{"text":"cat"},"m":"up-m1"}` ||
		c["headers"].(map[string]any)["Authorization"] != "Bearer [hidden]" || !strings.Contains(stringify(c["logs"]), "rewriting") {
		t.Errorf("candidate = %s", stringify(c))
	}
	signed := run(map[string]any{"method": "post", "path": "/v1/signed", "body": map[string]any{"model": "m1"}}, 200)
	mustContain(t, "signed", stringify(signed), `"X-Sign":"[hidden]"`)
	boom := run(map[string]any{"method": "POST", "path": "/v1/jobs", "body": map[string]any{"model": "m1", "prompt": "boom"}}, 200)
	mustContain(t, "handler error", stringify(boom), "handler broke")
	run(map[string]any{"method": "POST", "path": "/v1/nope"}, 422)
	run(map[string]any{"method": "POST", "path": "https://evil.test/v1/jobs"}, 422)
	run(map[string]any{"method": "POST", "path": "/v1/jobs", "body": map[string]any{"prompt": "x"}}, 422)
	e.mustDo(e.carol, "POST", path, req, 403)
	e.pluginRoutes(false)
	if out := run(req, 200); out["enabled"] != false || len(out["candidates"].([]any)) != 1 {
		t.Errorf("switched off = %v", out)
	}
	if a.hits.Load() != 0 || logs() != before {
		t.Errorf("a dry run had effects: %d upstream calls, %d logs", a.hits.Load(), logs()-before)
	}
}

// drainUpstream sends one event, waits for go, then the usage.
func drainUpstream(t *testing.T, first, last string) (u *rawUpstream, resume, gone chan struct{}) {
	u = newRawUpstream(t, "drain")
	resume, gone = make(chan struct{}, 4), make(chan struct{}, 4)
	u.set(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		sse(w, first)
		select {
		case <-r.Context().Done():
			gone <- struct{}{}
			return
		case <-resume:
		}
		sse(w, last)
		sse(w, "[DONE]")
	})
	return u, resume, gone
}

// hangUp starts a stream, reads its first line and disconnects.
func hangUp(t *testing.T, base, path, key, body string) {
	t.Helper()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	res := gwPost(t, ctx, base, path, key, body)
	defer res.Body.Close()
	if line, err := bufio.NewReader(res.Body).ReadString('\n'); err != nil {
		rest, _ := io.ReadAll(res.Body)
		t.Fatalf("no output: %d %s %s %v", res.StatusCode, line, rest, err)
	}
}

func TestDisconnectDrain(t *testing.T) {
	e, _, key := setupHandlers(t)
	base := e.h.srv.URL
	const chatFirst = `{"id":"c","object":"chat.completion.chunk","choices":[{"index":0,"delta":{"content":"hi"}}]}`
	const chatLast = `{"id":"c","object":"chat.completion.chunk","choices":[{"index":0,"delta":{},"finish_reason":"stop"}],"usage":{"prompt_tokens":5,"completion_tokens":6,"total_tokens":11}}`
	chatUp, chatGo, chatGone := drainUpstream(t, chatFirst, chatLast)
	rawUp, rawGo, rawGone := drainUpstream(t, `{"text":"a"}`, `{"usage":{"in":5,"out":6}}`)
	e.channel(e.admin, map[string]any{"name": "chat", "type": "openai", "baseUrl": chatUp.srv.URL, "scope": "global", "models": models("chat-m")})
	p := e.rawPlugin("acme.drain")
	v := p.approve(e, p.publish(e, "acme.drain", "1.0.0", strings.ReplaceAll(`[{"base":"raw","method":"POST","path":"/v9/plain","upstreamPath":"/story","model":"/model","stream":"always","text":["/prompt"],"usage":{"input":"/usage/in","output":"/usage/out"}}]`, "\n", "")), 200)
	e.rawChannel("drain", v["id"].(string), rawUp, 0, "raw-m")
	e.price("chat-m")
	e.price("raw-m")

	// The same channel through an edge node.
	secret := strings.Repeat("s", 32)
	tls := httptest.NewTLSServer(chatUp.srv.Config.Handler)
	defer tls.Close()
	id := e.channel(e.admin, map[string]any{"name": "edge", "type": "openai", "baseUrl": tls.URL, "scope": "global", "models": models("edge-m")})
	e.price("edge-m")
	e.mustDo(e.admin, "POST", "/api/admin/edges", map[string]any{"id": "sh", "secret": secret, "channelIds": []string{id}, "enabled": true, "baseUrl": "https://127.0.0.1:48111/v1", "version": 0}, 200)
	master := httptest.NewTLSServer(e.app.Handler())
	defer master.Close()
	transport := tls.Client().Transport.(*http.Transport).Clone()
	transport.DialContext = loopback.DialContext
	defer transport.CloseIdleConnections()
	handler, err := gateway.NewEdgeHandler(master.URL, "sh", secret, master.Client().Transport, transport)
	if err != nil {
		t.Fatal(err)
	}
	if err := handler.StartOutbox(t.Context(), t.TempDir()); err != nil {
		t.Fatal(err)
	}
	edge := httptest.NewServer(handler)
	defer edge.Close()

	cases := []struct {
		name, base, path, model string
		resume, gone            chan struct{}
	}{
		{"chat", base, "/v1/chat/completions", "chat-m", chatGo, chatGone},
		{"raw", base, "/v9/plain", "raw-m", rawGo, rawGone},
		{"edge", edge.URL, "/v1/chat/completions", "edge-m", chatGo, chatGone},
	}
	logged := func(model string, want string) map[string]any {
		t.Helper()
		var l map[string]any
		for range 40 {
			_ = e.app.FlushLogs(context.Background())
			items := e.mustDo(e.admin, "GET", "/api/logs?pageSize=1&model="+model, nil, 200)["items"].([]any)
			if len(items) > 0 {
				if l = items[0].(map[string]any); fmt.Sprint(l["charge"]) == want {
					return l
				}
			}
			time.Sleep(50 * time.Millisecond)
		}
		t.Errorf("%s: charge %v, want %s (%v)", model, l["charge"], want, l["statusCode"])
		return l
	}
	body := func(model string) string {
		return `{"model":"` + model + `","stream":true,"prompt":"x","messages":[{"role":"user","content":"hello"}]}`
	}
	for _, c := range cases { // default: stop at once
		hangUp(t, c.base, c.path, key, body(c.model))
		select {
		case <-c.gone:
		case <-time.After(3 * time.Second):
			t.Fatalf("%s: upstream not cancelled by default", c.name)
		}
	}
	e.setting("disconnectDrainSeconds", 10)
	time.Sleep(100 * time.Millisecond)
	for _, c := range cases {
		hangUp(t, c.base, c.path, key, body(c.model))
		select {
		case <-c.gone:
			t.Fatalf("%s: upstream cancelled while draining", c.name)
		case <-time.After(300 * time.Millisecond):
		}
		c.resume <- struct{}{}
		if l := logged(c.model, "11"); fmt.Sprint(l["statusCode"]) != "499" {
			t.Errorf("%s status = %v", c.name, l["statusCode"])
		} else if c.name == "edge" && l["fallbackPath"].([]any)[0].(map[string]any)["executionNode"] != "sh" {
			t.Errorf("not executed on the edge: %v", l["fallbackPath"])
		}
	}
	e.setting("disconnectDrainSeconds", 1) // and it ends on time
	time.Sleep(100 * time.Millisecond)
	hangUp(t, base, "/v9/plain", key, body("raw-m"))
	select {
	case <-rawGone:
	case <-time.After(4 * time.Second):
		t.Fatal("draining did not end")
	}
}

func TestAutoCacheControl(t *testing.T) {
	e := setupGateway(t)
	up := newRawUpstream(t, "claude")
	up.set(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"id":"m","type":"message","role":"assistant","model":"up","content":[{"type":"text","text":"hi"}],"stop_reason":"end_turn","usage":{"input_tokens":1,"output_tokens":1}}`)
	})
	id := e.channel(e.admin, map[string]any{"name": "claude", "type": "anthropic", "baseUrl": up.srv.URL, "scope": "global", "models": models("claude-m")})
	_, key := e.key(e.carol, map[string]any{"name": "k"})
	const chatReq = `{"model":"claude-m","messages":[{"role":"system","content":"be nice"},{"role":"user","content":"hello"}]}`
	const native = `{"model":"claude-m","max_tokens":9,"system":"be nice","messages":[{"role":"user","content":"hello"}]}`
	send := func(path, body string) string {
		t.Helper()
		resp, out := rawDo(t, "POST", e.h.srv.URL+path, key, body)
		expect(t, path, resp, out, 200)
		return up.last.Load().(rawCall).body
	}
	if b := send("/v1/chat/completions", chatReq); strings.Contains(b, "cache_control") {
		t.Errorf("breakpoints by default: %s", b)
	}
	ch := e.mustDo(e.admin, "GET", "/api/channels/"+id, nil, 200)
	e.mustDo(e.admin, "PATCH", "/api/channels/"+id, map[string]any{"version": ch["version"], "config": map[string]any{"autoCacheControl": true}}, 200)
	time.Sleep(100 * time.Millisecond)
	if b := send("/v1/chat/completions", chatReq); strings.Count(b, `"cache_control"`) != 2 {
		t.Errorf("breakpoints: %s", b)
	}
	if b := send("/v1/messages", native); strings.Contains(b, "cache_control") {
		t.Errorf("a native request was changed: %s", b)
	}
}
