package channel

import (
	"testing"

	"github.com/google/uuid"

	"omnigate/internal/plugin"
	"omnigate/internal/protocol"
)

func routeRuntime(t testing.TB, platform bool, routes ...plugin.Route) *Runtime {
	t.Helper()
	rt := &Runtime{Channel: Channel{ID: uuid.New(), Type: TypeOpenAI}, platform: platform,
		Plugin: &plugin.Loaded{VersionID: uuid.New(), Key: "acme.x", Manifest: &plugin.Manifest{Routes: routes}}}
	rt.setNative()
	if err := rt.setRaw(); err != nil {
		t.Fatal(err)
	}
	return rt
}

func rawRoute(method, path, model string) plugin.Route {
	return plugin.Route{Base: plugin.BaseRaw, Method: method, Path: path, UpstreamPath: "/x", Model: model}
}

func reasons(tb *RouteTable) map[uuid.UUID]string {
	out := map[uuid.UUID]string{}
	for _, i := range tb.Infos() {
		out[i.RT.ID] = i.Reason
	}
	return out
}

func always(*Runtime) bool { return true }

func TestRouteTable(t *testing.T) {
	a := routeRuntime(t, true, rawRoute("GET", "/v1/videos/{id}", ""), rawRoute("GET", "/v1/videos/list", ""), rawRoute("POST", "/v1/videos", "/model"))
	b := routeRuntime(t, true, rawRoute("POST", "/v1/videos", "/model"))
	private := routeRuntime(t, false, rawRoute("POST", "/v1/videos", "/model"))
	bad := routeRuntime(t, true, rawRoute("POST", "/v1/videos", "/input/model"))
	off := routeRuntime(t, true, rawRoute("POST", "/v1/off", "/model"))
	tb := buildRoutes([]*Runtime{a, b, private, bad, off}, nil, func(rt *Runtime) bool { return rt != off })

	for path, want := range map[string]string{"/v1/videos/list": "/v1/videos/list", "/v1/videos/abc": "/v1/videos/{id}", "/v1/videos/a%20b": "/v1/videos/{id}"} {
		if e := tb.Match("GET", path); e == nil || e.Route.Path != want {
			t.Errorf("%s matched %+v", path, e)
		}
	}
	for _, x := range [][2]string{{"PUT", "/v1/videos"}, {"GET", "/v1/videos"}, {"GET", "/v1/videos/a%2Fb"}, {"GET", "/v1/videos/.."}, {"POST", "/v1/off"}} {
		if tb.Match(x[0], x[1]) != nil {
			t.Errorf("%v matched", x)
		}
	}
	e := tb.Match("POST", "/v1/videos")
	if e == nil || len(e.Providers) != 2 || e.Provider(a.ID) == nil || e.Provider(b.ID) == nil || e.Provider(bad.ID) != nil {
		t.Fatalf("providers = %+v", e)
	}
	if r := reasons(tb); r[a.ID] != "" || r[private.ID] != RouteNotPlatform || r[bad.ID] != RouteConflict {
		t.Errorf("reasons = %v", r)
	}

	// The declaration in effect stays, whatever the channel order.
	next := buildRoutes([]*Runtime{bad, a, b}, tb, always)
	if r := reasons(next); r[a.ID] != "" || r[bad.ID] != RouteConflict {
		t.Errorf("after reload = %v", r)
	}
	if r := reasons(buildRoutes([]*Runtime{bad}, next, always)); r[bad.ID] != "" {
		t.Errorf("conflict remains without its counterpart: %v", r)
	}
	if (*RouteTable)(nil).Match("POST", "/v1/videos") != nil {
		t.Error("nil table matched")
	}
}

func TestNativeDialects(t *testing.T) {
	native := func(bases ...string) *Runtime {
		var rs []plugin.Route
		for _, b := range bases {
			rs = append(rs, plugin.Route{Base: b, UpstreamPath: "/p", Auth: "bearer"})
		}
		return routeRuntime(t, true, rs...)
	}
	all := native(plugin.BaseChat, plugin.BaseResponses, plugin.BaseMessages)
	one := native(plugin.BaseResponses)
	raw := routeRuntime(t, true, rawRoute("POST", "/v1/videos", "/model"))
	old := &Runtime{Channel: Channel{Type: TypeOpenAI}}
	for _, d := range []string{protocol.OpenAIChat, protocol.OpenAIResponses, protocol.Anthropic} {
		if got := all.Dialect(d, "m"); got != d {
			t.Errorf("all: %s → %s", d, got)
		}
		if got := one.Dialect(d, "m"); got != protocol.OpenAIResponses {
			t.Errorf("responses only: %s → %s", d, got)
		}
		if !all.Supports(d) || !one.Supports(d) || raw.Supports(d) || !old.Supports(d) {
			t.Errorf("supports %s: %v %v %v %v", d, all.Supports(d), one.Supports(d), raw.Supports(d), old.Supports(d))
		}
	}
	if !raw.Supports(protocol.OpenAIEmbeddings) {
		t.Error("routes must not affect embeddings")
	}
}

func BenchmarkRouteMatch(b *testing.B) {
	var rs []plugin.Route
	for _, p := range []string{"/v1/a/{x}", "/v1/b/{x}", "/v1/c/{x}", "/v1/d/{x}", "/v1/videos/{id}"} {
		rs = append(rs, rawRoute("GET", p, ""))
	}
	for name, tb := range map[string]*RouteTable{"empty": buildRoutes(nil, nil, always), "routes": buildRoutes([]*Runtime{routeRuntime(b, true, rs...)}, nil, always)} {
		b.Run(name, func(b *testing.B) {
			b.ReportAllocs()
			for b.Loop() {
				tb.Match("GET", "/v1/videos/abc")
			}
		})
	}
}
