package plugin

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/google/uuid"
)

const handlerSource = `import { definePlugin } from "@omnigate/plugin-sdk"
export default definePlugin({ routes: { h: {
  request(req, ctx) {
    const b = req.body || {}
    ctx.state.n = 1
    if (b.op === "path") return { path: b.path }
    if (b.op === "headers") return { headers: { "X-Key": og.secret("apiKey"), Cookie: "c=1", Host: "evil", "X-Bad": b.value || "ok" } }
    if (b.op === "body") return { body: b.value }
    if (b.op === "throw") throw new Error("boom")
    if (b.op === "string") return "x"
    if (b.op === "loop") for (;;) {}
    return {}
  },
  response(res, ctx) { return res.body.bad ? { nope: 1 } : { body: { n: ctx.state.n, status: res.status, from: res.body.id } } },
  event(ev, ctx) {
    ctx.state.n = (ctx.state.n || 0) + 1
    if (ev.data === "drop") return null
    if (ev.data === "two") return [{ data: "a\r\nb" }, { event: "e", data: { n: ctx.state.n } }]
    if (ev.data === "bad") return { event: "a\nb", data: 1 }
    if (ev.data === "nodata") return { event: "a" }
    return ev
  },
} } })
`

const handlerRoute = `[{"base":"raw","method":"POST","path":"/v1/h","upstreamPath":"/h","model":"/model","stream":"/stream","text":["/p"],"usage":"perRequest","handler":{"name":"h","on":["request","response","event"]}}]`

func handlerFiles(routes, src string) map[string]string {
	return map[string]string{"src/index.ts": src, "manifest.json": `{"id":"acme.h","name":"H","version":"1.0.0","sdk":1,"extends":"openai.chat","entry":"src/index.ts",
	 "permissions":{"network":["$baseUrl"],"secrets":["apiKey"],"schedule":[]},"capabilities":{},"hooks":[],"uiContributions":[],"routes":` + routes + `}`}
}

func TestRouteHandlerValidation(t *testing.T) {
	s := testService()
	build := func(routes, src string) string {
		r := Build(handlerFiles(routes, src), false)
		s.checkExports(r)
		var out []string
		for _, d := range r.Diagnostics {
			out = append(out, d.Message)
		}
		return strings.Join(out, "\n")
	}
	if got := build(handlerRoute, handlerSource); got != "" {
		t.Fatalf("valid plugin: %s", got)
	}
	for name, c := range map[string]struct{ old, new, want string }{
		"name":      {`"name":"h"`, `"name":"1-x"`, "handler.name"},
		"empty":     {`["request","response","event"]`, `[]`, "至少需要一项"},
		"unknown":   {`"event"]`, `"close"]`, `"close"`},
		"duplicate": {`"event"]`, `"request"]`, "重复"},
		"no stream": {`"stream":"/stream"`, `"stream":"never"`, "只能用于流式"},
		"missing":   {`"name":"h"`, `"name":"other"`, "routes.other.request"},
		"no auth":   {`{"name":"h","on":["request","response","event"]}`, `{"name":"h","on":["response"]},"auth":"none"`, "none"},
	} {
		if got := build(strings.Replace(handlerRoute, c.old, c.new, 1), handlerSource); !strings.Contains(got, c.want) {
			t.Errorf("%s: missing %q in %q", name, c.want, got)
		}
	}
}

func handlerSession(t *testing.T) *RouteSession {
	t.Helper()
	files := handlerFiles(handlerRoute, handlerSource)
	r := Build(files, false)
	s := testService()
	s.checkExports(r)
	if !r.OK {
		t.Fatalf("%+v", r.Diagnostics)
	}
	prog, err := s.engine.Program("test", r.bundle)
	if err != nil {
		t.Fatal(err)
	}
	l := &Loaded{Key: "acme.h", Version: "1.0.0", Manifest: r.Manifest, prog: prog, svc: s}
	rs, err := l.newRouteSession(context.Background(), ChannelEnv{ID: uuid.New(), BaseURL: "https://api.example.com", Secrets: map[string]string{"apiKey": "sk-real"}}, "h", nil, 4)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(rs.Close)
	return rs
}

func TestRouteHandlerStages(t *testing.T) {
	ctx := context.Background()
	in := func(body string) RouteRequest {
		return RouteRequest{Method: "POST", Path: "/h?q=1", Params: map[string]string{}, Headers: map[string]string{"A": "b"}, Body: json.RawMessage(body), Model: "m"}
	}
	rs := handlerSession(t)

	// Omitted fields keep their exact bytes.
	big := `{"big":12345678901234567890, "x":  1}`
	out, err := rs.Request(ctx, in(big))
	if err != nil || out.Path != "/h?q=1" || out.Headers["A"] != "b" || string(out.Body) != big {
		t.Fatalf("unchanged = %+v %v", out, err)
	}
	out, err = rs.Request(ctx, in(`{"op":"headers"}`))
	if err != nil || out.Headers["X-Key"] != "sk-real" || out.Headers["A"] != "" || len(out.Headers) != 2 {
		t.Fatalf("headers = %+v %v", out.Headers, err)
	}
	if out, err = rs.Request(ctx, in(`{"op":"path","path":"/a/b?c=1"}`)); err != nil || out.Path != "/a/b?c=1" {
		t.Fatalf("path = %+v %v", out, err)
	}
	if out, err = rs.Request(ctx, in(`{"op":"body","value":null}`)); err != nil || out.Body != nil {
		t.Fatalf("no body = %+v %v", out, err)
	}
	for _, p := range []string{"https://evil.test/", "//evil.test/", "x", "/a/../b", "/a/%2e%2e/b", `/\\evil`, "/a#b", ""} {
		b, _ := json.Marshal(map[string]string{"op": "path", "path": p})
		if out, err := rs.Request(ctx, in(string(b))); err == nil {
			t.Errorf("path %q accepted: %s", p, out.Path)
		}
	}
	for _, b := range []string{`{"op":"headers","value":"a\r\nb: c"}`, `{"op":"throw"}`, `{"op":"string"}`} {
		if _, err := rs.Request(ctx, in(b)); err == nil {
			t.Errorf("%s accepted", b)
		}
	}
	get := in(`{"op":"body","value":{}}`)
	get.Method = "GET"
	if _, err := rs.Request(ctx, get); err == nil {
		t.Error("GET with a body accepted")
	}

	// Stages share ctx.state.
	body, err := rs.Response(ctx, 200, nil, []byte(`{"id":"x"}`))
	if err != nil || string(body) != `{"n":1,"status":200,"from":"x"}` {
		t.Fatalf("response = %s %v", body, err)
	}
	for _, b := range []string{`{"bad":1}`, `not json`} {
		if _, err := rs.Response(ctx, 200, nil, []byte(b)); err == nil {
			t.Errorf("response %s accepted", b)
		}
	}
	evs, err := rs.Event(ctx, "", []byte("[DONE]"))
	if err != nil || len(evs) != 1 || string(evs[0].Data) != "[DONE]" {
		t.Fatalf("event = %+v %v", evs, err)
	}
	if evs, err = rs.Event(ctx, "", []byte("drop")); err != nil || len(evs) != 0 {
		t.Fatalf("dropped = %+v %v", evs, err)
	}
	evs, err = rs.Event(ctx, "", []byte("two"))
	if err != nil || len(evs) != 2 || string(evs[0].Data) != "a\nb" || evs[1].Name != "e" || string(evs[1].Data) != `{"n":4}` {
		t.Fatalf("two = %+v %v", evs, err)
	}
	for _, d := range []string{"bad", "nodata"} {
		if _, err := rs.Event(ctx, "", []byte(d)); err == nil {
			t.Errorf("event %s accepted", d)
		}
	}
	// An endless loop is stopped.
	if _, err := handlerSession(t).Request(ctx, in(`{"op":"loop"}`)); err == nil {
		t.Error("endless handler returned")
	}
}
