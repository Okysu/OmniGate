package app_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"omnigate/internal/control"
	"omnigate/internal/gateway"
)

// Raw plugin routes (docs/contracts/plugin-routes.md §12).

type rawCall struct {
	method, path, query, body string
	header                    http.Header
}

type rawUpstream struct {
	srv   *httptest.Server
	hits  atomic.Int64
	last  atomic.Value // rawCall
	reply atomic.Value // func(http.ResponseWriter, *http.Request)
}

func newRawUpstream(t *testing.T, name string) *rawUpstream {
	u := &rawUpstream{}
	u.set(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Set-Cookie", "omnigate_session=evil")
		w.Header().Set("X-Internal", "secret")
		fmt.Fprintf(w, `{"id":"task-%s","from":%q,"usage":{"in":100,"cached":40,"out":7}}`, name, name)
	})
	u.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		u.hits.Add(1)
		u.last.Store(rawCall{r.Method, r.URL.EscapedPath(), r.URL.RawQuery, string(b), r.Header.Clone()})
		u.reply.Load().(func(http.ResponseWriter, *http.Request))(w, r)
	}))
	t.Cleanup(u.srv.Close)
	return u
}

func (u *rawUpstream) set(f func(http.ResponseWriter, *http.Request)) { u.reply.Store(f) }

// videoRoutes are the routes of a plugin whose upstream prefix is up.
func videoRoutes(up string) string {
	return `[{"base":"openai.chat"},
	{"base":"raw","method":"POST","path":"/v1/videos","upstreamPath":"` + up + `","model":"/model","stream":"never","text":["/prompt"],"usage":"perRequest","query":["trace"],"forwardHeaders":["X-Feature"],"task":{"kind":"video","create":"/id"}},
	{"base":"raw","method":"GET","path":"/v1/videos/{id}","upstreamPath":"` + up + `/{id}","task":{"kind":"video","lookup":"id"}},
	{"base":"raw","method":"DELETE","path":"/v1/videos/{id}","upstreamPath":"` + up + `/{id}","task":{"kind":"video","lookup":"id"}},
	{"base":"raw","method":"POST","path":"/v2/gen/{model}:run","upstreamPath":"/gen/{model}:run","model":"path:model","stream":"/stream","text":["/input"],"usage":{"inputTotal":"/usage/in","cacheRead":"/usage/cached","output":"/usage/out"},"auth":"header:x-goog-api-key"}]`
}

type rawPlugin struct {
	id    string
	draft int
}

func rawFiles(key, version, routes string) map[string]string {
	return map[string]string{
		"manifest.json": fmt.Sprintf(`{"id":%q,"name":%q,"version":%q,"sdk":1,"extends":"openai.chat","entry":"src/index.ts",
		 "permissions":{"network":["$baseUrl"],"secrets":["apiKey"],"schedule":[]},"capabilities":{},"hooks":[],"uiContributions":[],"routes":%s}`, key, key, version, routes),
		"src/index.ts": "import { definePlugin } from \"@omnigate/plugin-sdk\"\nexport default definePlugin({})\n",
	}
}

func (e *gwEnv) rawPlugin(key string) *rawPlugin {
	e.t.Helper()
	pl := e.mustDo(e.admin, http.MethodPost, "/api/plugins", map[string]any{"id": key, "name": key}, 201)
	id := pl["id"].(string)
	d := e.mustDo(e.admin, http.MethodGet, "/api/plugins/"+id+"/draft", nil, 200)
	return &rawPlugin{id: id, draft: int(d["version"].(float64))}
}

// publish publishes a version without approving it.
func (p *rawPlugin) publish(e *gwEnv, key, version, routes string) map[string]any {
	e.t.Helper()
	v := e.publishPlugin(p.id, rawFiles(key, version, routes), p.draft, false)
	p.draft = int(e.mustDo(e.admin, http.MethodGet, "/api/plugins/"+p.id+"/draft", nil, 200)["version"].(float64))
	return v
}

func (p *rawPlugin) approve(e *gwEnv, v map[string]any, want int) map[string]any {
	e.t.Helper()
	if v["approval"] == "approved" {
		return v
	}
	return e.mustDo(e.admin, http.MethodPost, "/api/plugins/"+p.id+"/versions/"+v["id"].(string)+"/approve", map[string]any{"decision": "approve"}, want)
}

func (e *gwEnv) pluginRoutes(on bool) {
	e.t.Helper()
	st := e.mustDo(e.admin, http.MethodGet, "/api/admin/settings", nil, 200)
	e.mustDo(e.admin, http.MethodPatch, "/api/admin/settings", map[string]any{"version": st["version"], "settings": map[string]any{
		"gateway": map[string]any{"pluginRoutesEnabled": on}}}, 200)
}

func (e *gwEnv) rawChannel(name, version string, up *rawUpstream, prio int, ms ...string) string {
	return e.channel(e.admin, map[string]any{"name": name, "pluginVersionId": version, "scope": "global", "baseUrl": up.srv.URL + "/base",
		"apiKey": "sk-raw-secret-0123456789", "priority": prio, "models": models(ms...)})
}

func rawDo(t *testing.T, method, url, key, body string, hdr ...string) (*http.Response, string) {
	t.Helper()
	req, err := http.NewRequest(method, url, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	req.Header.Set("Authorization", "Bearer "+key)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	for i := 0; i+1 < len(hdr); i += 2 {
		req.Header.Set(hdr[i], hdr[i+1])
	}
	resp, err := (&http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp, string(b)
}

func expect(t *testing.T, what string, resp *http.Response, body string, code int, wants ...string) {
	t.Helper()
	if resp.StatusCode != code {
		t.Fatalf("%s = %d (want %d): %s", what, resp.StatusCode, code, body)
	}
	mustContain(t, what, body, wants...)
}

func TestPluginRawRoutes(t *testing.T) {
	e := setupGateway(t)
	base := e.h.srv.URL
	a, b := newRawUpstream(t, "a"), newRawUpstream(t, "b")
	pa, pb := e.rawPlugin("acme.alpha"), e.rawPlugin("acme.beta")
	va := pa.publish(e, "acme.alpha", "1.0.0", videoRoutes("/videos"))
	if va["approval"] != "pending" {
		t.Fatalf("new routes must be approved: %v", va["approval"])
	}
	va = pa.approve(e, va, 200)
	vb := pb.approve(e, pb.publish(e, "acme.beta", "1.0.0", videoRoutes("/other/jobs")), 200)
	ca := e.rawChannel("alpha", va["id"].(string), a, 0, "veo", "gem")
	cb := e.rawChannel("beta", vb["id"].(string), b, 0, "sora")
	e.mustDo(e.admin, http.MethodPost, "/api/admin/prices", map[string]any{"kind": "sell", "model": "veo", "perRequest": "2"}, 201)
	e.mustDo(e.admin, http.MethodPost, "/api/admin/prices", map[string]any{"kind": "sell", "model": "gem", "inputPerM": "1000000", "cacheReadPerM": "100000", "outputPerM": "2000000"}, 201)
	_, carol := e.key(e.carol, map[string]any{"name": "carol"})
	_, alice := e.key(e.admin, map[string]any{"name": "alice"})

	// Off by default: unknown endpoint under /v1, the web app elsewhere.
	video := `{"model":"veo","prompt":"a cat","keep":{"n":1.50}}`
	resp, body := rawDo(t, "POST", base+"/v1/videos", carol, video)
	expect(t, "disabled", resp, body, 400, "unknown endpoint")
	if a.hits.Load() != 0 {
		t.Fatal("disabled route reached the upstream")
	}
	e.pluginRoutes(true)

	// Same address, different plugins by model; the body only changes at the model.
	resp, body = rawDo(t, "POST", base+"/v1/videos?trace=1&key=leak", carol, video, "Cookie", "omnigate_session=x", "X-Feature", "on", "X-Other", "no")
	expect(t, "create on alpha", resp, body, 200, `"id":"task-a"`)
	c := a.last.Load().(rawCall)
	if c.path != "/base/videos" || c.query != "trace=1" || c.body != strings.Replace(video, `"veo"`, `"up-veo"`, 1) {
		t.Errorf("upstream call = %+v", c)
	}
	if c.header.Get("Authorization") != "Bearer sk-raw-secret-0123456789" || c.header.Get("Cookie") != "" || c.header.Get("X-Feature") != "on" || c.header.Get("X-Other") != "" {
		t.Errorf("upstream headers = %v", c.header)
	}
	h := resp.Header
	if h.Get("Set-Cookie") != "" || h.Get("X-Internal") != "" || h.Get("X-Content-Type-Options") != "nosniff" || !strings.Contains(h.Get("Content-Security-Policy"), "sandbox") {
		t.Errorf("response headers = %v", h)
	}
	l := e.lastLog(e.admin, "")
	if l["path"] != "/v1/videos" && l["requestPath"] != "/v1/videos" || l["inbound"] != "raw" || fmt.Sprint(l["charge"]) != "2" {
		t.Errorf("create log = %v", l)
	}
	resp, body = rawDo(t, "POST", base+"/v1/videos", carol, `{"model":"sora","prompt":"x"}`)
	expect(t, "create on beta", resp, body, 200, `"id":"task-b"`)
	if c := b.last.Load().(rawCall); c.path != "/base/other/jobs" {
		t.Errorf("beta path = %s", c.path)
	}

	// Lookups return to the creating channel, free of charge, for the owner only.
	resp, body = rawDo(t, "GET", base+"/v1/videos/task-a", carol, "")
	expect(t, "lookup a", resp, body, 200)
	if c := a.last.Load().(rawCall); c.method != "GET" || c.path != "/base/videos/task-a" {
		t.Errorf("lookup call = %+v", c)
	}
	l = e.lastLog(e.admin, "")
	if p := fmt.Sprint(l["path"], l["requestPath"]); !strings.Contains(p, "/v1/videos/{id}") || strings.Contains(stringify(l), "task-a") || fmt.Sprint(l["charge"]) != "0" {
		t.Errorf("lookup log = %v", l)
	}
	resp, body = rawDo(t, "DELETE", base+"/v1/videos/task-b", carol, "")
	expect(t, "delete b", resp, body, 200)
	if c := b.last.Load().(rawCall); c.method != "DELETE" || c.path != "/base/other/jobs/task-b" {
		t.Errorf("delete call = %+v", c)
	}
	n := a.hits.Load()
	resp, other := rawDo(t, "GET", base+"/v1/videos/task-a", alice, "")
	expect(t, "other user", resp, other, 404)
	resp, none := rawDo(t, "GET", base+"/v1/videos/task-zzz", alice, "")
	expect(t, "unknown task", resp, none, 404)
	if other != none || a.hits.Load() != n {
		t.Errorf("foreign task distinguishable: %s / %s", other, none)
	}
	_, limited := e.key(e.carol, map[string]any{"name": "sora only", "policy": map[string]any{"allowedModels": []string{"sora"}}})
	resp, body = rawDo(t, "GET", base+"/v1/videos/task-a", limited, "")
	expect(t, "key without the model", resp, body, 404)

	// Model in the path outside /v1, other credentials, usage from a stream.
	a.set(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/event-stream")
		for _, d := range []string{`{"usage":{"in":100,"cached":40,"out":1}}`, `{"x":1}`, `{"usage":{"in":100,"cached":40,"out":7}}`} {
			fmt.Fprintf(w, "event: chunk\ndata: %s\n\n", d)
			w.(http.Flusher).Flush()
		}
	})
	resp, body = rawDo(t, "POST", base+"/v2/gen/gem:run", carol, `{"stream":true,"input":[{"text":"hello"}]}`)
	expect(t, "stream", resp, body, 200, "event: chunk\ndata: {\"x\":1}\n\n")
	if c := a.last.Load().(rawCall); c.path != "/base/gen/up-gem:run" || c.header.Get("X-Goog-Api-Key") != "sk-raw-secret-0123456789" || c.header.Get("Authorization") != "" {
		t.Errorf("path model call = %+v", c)
	}
	l = e.lastLog(e.admin, "")
	// 60 uncached × 1 + 40 cached × 0.1 + 7 × 2
	if fmt.Sprint(l["charge"]) != "78" || l["stream"] != true {
		t.Errorf("stream log = %v", l)
	}

	// Input checks.
	resp, body = rawDo(t, "POST", base+"/v1/videos", carol, `{"prompt":"x"}`)
	expect(t, "missing model", resp, body, 400, "model is required")
	resp, body = rawDo(t, "POST", base+"/v1/videos", carol, video, "Content-Type", "multipart/form-data; boundary=x")
	expect(t, "media type", resp, body, 415)
	resp, body = rawDo(t, "POST", base+"/v1/videos", carol, `{"model":"nope","prompt":"x"}`)
	expect(t, "unknown model", resp, body, 404, "is not available for this API key")
	resp, body = rawDo(t, "POST", base+"/v1/videos", "bad-key", video)
	expect(t, "bad key", resp, body, 401)
	if r, b := e.carol.do(http.MethodPost, "/v1/videos", map[string]any{"model": "veo"}); r.StatusCode != 401 {
		t.Fatalf("console session accepted: %d %v", r.StatusCode, b)
	}

	// Nothing a browser could run or follow passes.
	for name, f := range map[string]func(http.ResponseWriter){
		"html": func(w http.ResponseWriter) {
			w.Header().Set("Content-Type", "text/html")
			fmt.Fprint(w, "<script>evil</script>")
		},
		"svg": func(w http.ResponseWriter) {
			w.Header().Set("Content-Type", "image/svg+xml")
			fmt.Fprint(w, "<svg>evil</svg>")
		},
		"redirect": func(w http.ResponseWriter) { w.Header().Set("Location", "https://evil.test/"); w.WriteHeader(302) },
	} {
		a.set(func(w http.ResponseWriter, _ *http.Request) { f(w) })
		resp, body = rawDo(t, "POST", base+"/v1/videos", carol, video)
		if resp.StatusCode != 502 || strings.Contains(body, "evil") || resp.Header.Get("Location") != "" || resp.Header.Get("Content-Type") != "application/json" {
			t.Errorf("%s passed: %d %v %s", name, resp.StatusCode, resp.Header, body)
		}
		if l := e.lastLog(e.admin, ""); fmt.Sprint(l["charge"]) != "0" {
			t.Errorf("%s was billed: %v", name, l)
		}
	}

	// Admin list.
	list := e.mustDo(e.admin, http.MethodGet, "/api/admin/gateway/routes", nil, 200)
	core, found := false, false
	for _, it := range list["items"].([]any) {
		m := it.(map[string]any)
		core = core || m["path"] == "/v1/chat/completions" && m["source"] == "core"
		if m["path"] == "/v1/videos" && m["method"] == "POST" {
			ps := m["providers"].([]any)
			found = len(ps) == 2 && ps[0].(map[string]any)["active"] == true && strings.Contains(stringify(m), `"unpricedModels":["sora"]`)
		}
	}
	if !core || !found {
		t.Errorf("route list = %s", stringify(list))
	}
	e.mustDo(e.carol, http.MethodGet, "/api/admin/gateway/routes", nil, 403)

	// Only the usage changed: still needs approval.
	v2 := pa.publish(e, "acme.alpha", "1.1.0", strings.Replace(videoRoutes("/videos"), `"usage":"perRequest"`, `"usage":{"images":"/n"}`, 1))
	if v2["approval"] != "pending" {
		t.Errorf("usage change auto-approved: %v", v2)
	}
	// A contradicting declaration of a served address cannot be approved.
	pc := e.rawPlugin("acme.gamma")
	vc := pc.publish(e, "acme.gamma", "1.0.0", strings.Replace(videoRoutes("/videos"), `"model":"/model"`, `"model":"/input/model"`, 1))
	mustContain(t, "conflict", stringify(pc.approve(e, vc, 409)), "plugin_route_conflict", "acme.")

	// The creating channel is gone.
	ch := e.mustDo(e.admin, http.MethodGet, "/api/channels/"+ca, nil, 200)
	e.mustDo(e.admin, http.MethodPatch, "/api/channels/"+ca, map[string]any{"status": "disabled", "version": ch["version"]}, 200)
	time.Sleep(50 * time.Millisecond)
	resp, body = rawDo(t, "GET", base+"/v1/videos/task-a", carol, "")
	expect(t, "disabled channel", resp, body, 503)
	// Meanwhile gamma can be approved, but alpha's channel can no longer be
	// enabled next to it once beta is gone too.
	bch := e.mustDo(e.admin, http.MethodGet, "/api/channels/"+cb, nil, 200)
	e.mustDo(e.admin, http.MethodPatch, "/api/channels/"+cb, map[string]any{"status": "disabled", "version": bch["version"]}, 200)
	time.Sleep(50 * time.Millisecond)
	vc = pc.approve(e, vc, 200)
	e.rawChannel("gamma", vc["id"].(string), a, 0, "other")
	time.Sleep(50 * time.Millisecond)
	ch = e.mustDo(e.admin, http.MethodGet, "/api/channels/"+ca, nil, 200)
	mustContain(t, "enable", stringify(e.mustDo(e.admin, http.MethodPatch, "/api/channels/"+ca, map[string]any{"status": "enabled", "version": ch["version"]}, 409)), "plugin_route_conflict")

	// Ownership is in the database, not in memory; expired tasks are pruned.
	ctx := context.Background()
	store := gateway.NewTaskStore(e.pool)
	cid := uuid.MustParse(e.userID(e.carol))
	if task, err := store.Find(ctx, cid, "video", "task-a", time.Now()); err != nil || task == nil || task.ChannelID.String() != ca || task.Model != "veo" {
		t.Fatalf("stored task = %+v %v", task, err)
	}
	if err := store.Prune(ctx, time.Now().Add(31*24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if task, err := store.Find(ctx, cid, "video", "task-a", time.Now()); err != nil || task != nil {
		t.Fatalf("task not pruned: %+v %v", task, err)
	}
}

func TestPluginRawRetryAndControl(t *testing.T) {
	e := setupGateway(t)
	base := e.h.srv.URL
	e.pluginRoutes(true)
	a, b := newRawUpstream(t, "a"), newRawUpstream(t, "b")
	const route = `[{"base":"raw","method":"POST","path":"/v2/safe","upstreamPath":"/x","model":"/model","stream":"never","text":["/prompt"],"usage":"perRequest"},
	 {"base":"raw","method":"POST","path":"/v2/always","upstreamPath":"/x","model":"/model","stream":"never","text":["/prompt"],"usage":"perRequest","retry":"always"},
	 {"base":"raw","method":"POST","path":"/v2/blind","upstreamPath":"/x","model":"/model","stream":"never","text":[],"usage":"perRequest"}]`
	p := e.rawPlugin("acme.retry")
	v := p.approve(e, p.publish(e, "acme.retry", "1.0.0", route), 200)["id"].(string)
	ca := e.rawChannel("first", v, a, 10, "m1")
	e.rawChannel("second", v, b, 0, "m1")
	_, key := e.key(e.carol, map[string]any{"name": "k"})
	status := func(code int) {
		a.set(func(w http.ResponseWriter, _ *http.Request) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(code)
			fmt.Fprint(w, `{"error":{"message":"nope"}}`)
		})
	}
	const body = `{"model":"m1","prompt":"hi"}`

	// Sent, then no answer within the channel timeout: not sent again.
	c := e.mustDo(e.admin, http.MethodGet, "/api/channels/"+ca, nil, 200)
	e.mustDo(e.admin, http.MethodPatch, "/api/channels/"+ca, map[string]any{"config": map[string]any{"timeoutSeconds": 1, "alwaysOn": true}, "version": c["version"]}, 200)
	time.Sleep(100 * time.Millisecond)
	a.set(func(_ http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-time.After(5 * time.Second):
		}
	})
	na, nb := a.hits.Load(), b.hits.Load()
	resp, out := rawDo(t, "POST", base+"/v2/safe", key, body)
	expect(t, "timeout", resp, out, 504)
	if a.hits.Load() != na+1 || b.hits.Load() != nb {
		t.Errorf("retried after a timeout (a %d, b %d)", a.hits.Load()-na, b.hits.Load()-nb)
	}

	status(500)
	na = a.hits.Load()
	resp, out = rawDo(t, "POST", base+"/v2/safe", key, body)
	if resp.StatusCode < 500 || b.hits.Load() != 0 || a.hits.Load() != na+1 {
		t.Fatalf("safe retry after 500: %d %s (a %d, b %d)", resp.StatusCode, out, a.hits.Load(), b.hits.Load())
	}
	resp, out = rawDo(t, "POST", base+"/v2/always", key, body)
	expect(t, "always", resp, out, 200, `"from":"b"`)
	status(429)
	na = a.hits.Load()
	resp, out = rawDo(t, "POST", base+"/v2/safe", key, body)
	expect(t, "safe after 429", resp, out, 200, `"from":"b"`)
	if a.hits.Load() != na+1 {
		t.Error("the 429 was never seen")
	}

	// A plugin with only raw routes serves no dialogue protocol.
	resp, out = rawDo(t, "POST", base+"/v1/chat/completions", key, chatBody)
	expect(t, "chat on a raw plugin", resp, out, 404)

	// Moderation: the declared text is screened, undeclared text is refused.
	jev := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var in map[string]any
		_ = json.NewDecoder(r.Body).Decode(&in)
		score := 0.01
		if strings.Contains(fmt.Sprint(in["state"]), "forbidden") {
			score = 0.98
		}
		fmt.Fprintf(w, `{"answers":{"c0":{"noul":%v}}}`, score)
	}))
	defer jev.Close()
	cfg := control.DefaultConfig()
	cfg.Enabled, cfg.BaseURL, cfg.Categories = true, jev.URL, []string{"custom"}
	cfg.Rules = []control.Rule{{ID: uuid.NewString(), Name: "r", Enabled: true, Models: []string{"m1"}, Action: "block"}}
	secret := "test"
	e.mustDo(e.admin, http.MethodPut, "/api/admin/control/settings", control.SaveInput{Config: cfg, APIKey: &secret}, 200)
	status(429)
	na, nb = a.hits.Load(), b.hits.Load()
	resp, out = rawDo(t, "POST", base+"/v2/always", key, `{"model":"m1","prompt":"forbidden thing"}`)
	expect(t, "screened", resp, out, 403)
	resp, out = rawDo(t, "POST", base+"/v2/blind", key, body)
	expect(t, "unscreenable", resp, out, 403, "moderation_unsupported")
	if a.hits.Load() != na || b.hits.Load() != nb {
		t.Error("a refused request reached the upstream")
	}
	resp, out = rawDo(t, "POST", base+"/v2/always", key, body)
	expect(t, "clean text", resp, out, 200)
}

// Native routes decide which dialogue protocols are passed through.
func TestPluginNativeRoutes(t *testing.T) {
	e := setupGateway(t)
	base := e.h.srv.URL
	up := newRawUpstream(t, "n")
	up.set(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/base/c":
			fmt.Fprint(w, `{"id":"c","object":"chat.completion","model":"m","choices":[{"index":0,"message":{"role":"assistant","content":"chat"},"finish_reason":"stop"}],"usage":{"prompt_tokens":3,"completion_tokens":1}}`)
		case "/base/r":
			fmt.Fprint(w, `{"id":"r","object":"response","status":"completed","model":"m","output":[{"type":"message","id":"x","role":"assistant","status":"completed","content":[{"type":"output_text","text":"responses","annotations":[]}]}],"usage":{"input_tokens":3,"output_tokens":1,"total_tokens":4}}`)
		case "/base/m":
			fmt.Fprint(w, `{"id":"m","type":"message","role":"assistant","model":"m","content":[{"type":"text","text":"messages"}],"stop_reason":"end_turn","usage":{"input_tokens":3,"output_tokens":1}}`)
		default:
			w.WriteHeader(404)
		}
	})
	p := e.rawPlugin("acme.native")
	const resp = `{"base":"openai.responses","upstreamPath":"/r","auth":"bearer"}`
	all := p.approve(e, p.publish(e, "acme.native", "1.0.0", `[{"base":"openai.chat","upstreamPath":"/c"},`+resp+`,{"base":"anthropic.messages","upstreamPath":"/m","auth":"x-api-key"}]`), 200)
	one := p.approve(e, p.publish(e, "acme.native", "1.1.0", `[`+resp+`]`), 200)
	e.rawChannel("all", all["id"].(string), up, 0, "m3")
	e.rawChannel("one", one["id"].(string), up, 0, "m1")
	_, key := e.key(e.carol, map[string]any{"name": "k"})
	call := func(path, model, want, wantPath string) {
		t.Helper()
		body := `{"model":"` + model + `","max_tokens":10,"messages":[{"role":"user","content":"hi"}]}`
		if path == "/v1/responses" {
			body = `{"model":"` + model + `","input":"hi"}`
		}
		r, out := rawDo(t, "POST", base+path, key, body)
		expect(t, path+" "+model, r, out, 200, want)
		c := up.last.Load().(rawCall)
		if c.path != wantPath {
			t.Errorf("%s %s went to %s, want %s", path, model, c.path, wantPath)
		}
		if anthropic := wantPath == "/base/m"; (c.header.Get("X-Api-Key") != "") != anthropic || (c.header.Get("Authorization") != "") == anthropic {
			t.Errorf("%s auth = %v", path, c.header)
		}
	}
	call("/v1/chat/completions", "m3", "chat", "/base/c")
	call("/v1/responses", "m3", "responses", "/base/r")
	call("/v1/messages", "m3", "messages", "/base/m")
	call("/v1/chat/completions", "m1", "responses", "/base/r")
	call("/v1/responses", "m1", "responses", "/base/r")
	call("/v1/messages", "m1", "responses", "/base/r")
}

// Requests keep one declaration while versions change under them.
func TestPluginRawConcurrentReload(t *testing.T) {
	e := setupGateway(t)
	e.pluginRoutes(true)
	up := newRawUpstream(t, "x")
	up.set(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		if want := strings.TrimPrefix(r.URL.Path, "/base/"); r.Header.Get("X-Auth-"+want) == "" {
			w.WriteHeader(400) // path of one version, credentials of another
			return
		}
		fmt.Fprint(w, `{}`)
	})
	route := func(v string) string {
		return `[{"base":"raw","method":"POST","path":"/v2/r","upstreamPath":"/` + v + `","model":"/model","stream":"never","text":[],"usage":"perRequest","auth":"header:X-Auth-` + v + `"}]`
	}
	p := e.rawPlugin("acme.swap")
	var ids []string
	for i, v := range []string{"one", "two"} {
		ids = append(ids, p.approve(e, p.publish(e, "acme.swap", fmt.Sprintf("1.%d.0", i), route(v)), 200)["id"].(string))
	}
	ch := e.rawChannel("swap", ids[0], up, 0, "m1")
	_, key := e.key(e.carol, map[string]any{"name": "k"})
	stop := make(chan struct{})
	var wg sync.WaitGroup
	var served atomic.Int64
	for range 6 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for {
				select {
				case <-stop:
					return
				default:
				}
				req, _ := http.NewRequest("POST", e.h.srv.URL+"/v2/r", strings.NewReader(`{"model":"m1"}`))
				req.Header.Set("Authorization", "Bearer "+key)
				req.Header.Set("Content-Type", "application/json")
				resp, err := http.DefaultClient.Do(req)
				if err != nil {
					t.Error(err)
					return
				}
				b, _ := io.ReadAll(resp.Body)
				resp.Body.Close()
				if resp.StatusCode != 200 {
					t.Errorf("during reload: %d %s", resp.StatusCode, b)
					return
				}
				served.Add(1)
			}
		}()
	}
	for i := range 12 {
		c := e.mustDo(e.admin, http.MethodGet, "/api/channels/"+ch, nil, 200)
		e.mustDo(e.admin, http.MethodPatch, "/api/channels/"+ch, map[string]any{"pluginVersionId": ids[(i+1)%2], "version": c["version"]}, 200)
		time.Sleep(20 * time.Millisecond)
	}
	close(stop)
	wg.Wait()
	if served.Load() < 20 {
		t.Errorf("only %d requests served", served.Load())
	}
}
