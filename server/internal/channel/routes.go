package channel

import (
	"net/http"
	"slices"

	"github.com/google/uuid"

	"omnigate/internal/apperr"
	"omnigate/internal/identity"
	"omnigate/internal/plugin"
	"omnigate/internal/protocol"
)

// Plugin routes (docs/contracts/plugin-routes.md): the dialogue protocols a
// channel speaks natively, and the table of raw routes on the gateway address.

// Raw route reasons (RouteInfo.Reason) for providers that serve no traffic.
const (
	RouteNotPlatform = "not_platform" // phase 1: raw routes need a platform channel
	RouteConflict    = "conflict"     // another plugin already serves the address differently
)

func (r *Runtime) setNative() {
	if r.Plugin != nil && r.Plugin.Manifest != nil {
		r.native, r.nativeDeclared = r.Plugin.Manifest.NativeRoutes()
	}
}

func (r *Runtime) nativeRoute(dialect string) *plugin.NativeRoute {
	for i := range r.native {
		if r.native[i].Dialect == dialect {
			return &r.native[i]
		}
	}
	return nil
}

func isDialogue(dialect string) bool {
	return dialect == protocol.OpenAIChat || dialect == protocol.OpenAIResponses || dialect == protocol.Anthropic
}

// Dialect is Channel.Dialect, following the protocols the plugin declares:
// the model's explicit protocol, then the client's own, then the native
// protocol needing the fewest conversions (declaration order breaks ties).
func (r *Runtime) Dialect(client, model string) string {
	if !r.nativeDeclared || len(r.native) == 0 || protocol.OpenAIOnly(client) {
		return r.Channel.Dialect(client, model)
	}
	for _, m := range r.Models {
		if m.Model == model && m.UpstreamProtocol == "responses" && r.nativeRoute(protocol.OpenAIResponses) != nil {
			return protocol.OpenAIResponses
		}
	}
	best := ""
	for _, n := range r.native {
		if best == "" || protocol.ConversionHops(client, n.Dialect) < protocol.ConversionHops(client, best) {
			best = n.Dialect
		}
	}
	return best
}

// Supports is Channel.Supports; a channel whose plugin declares only raw
// routes serves no dialogue protocol.
func (r *Runtime) Supports(client string) bool {
	if r.nativeDeclared && len(r.native) == 0 && !protocol.OpenAIOnly(client) {
		return false
	}
	return r.Channel.Supports(client)
}

// setAuth writes the channel key in the declared form (see plugin.AuthHeader).
func (r *Runtime) setAuth(h http.Header, auth string) {
	name, value := plugin.AuthHeader(auth), r.APIKey
	if auth == "bearer" {
		value = "Bearer " + value
	}
	h.Set(name, value)
}

// RawHeaders builds the headers of a raw route's upstream request without
// credentials: channel headers and the listed client headers.
func (r *Runtime) RawHeaders(route *plugin.RawRoute, client http.Header, userAgent string) http.Header {
	h := http.Header{}
	for _, name := range route.ForwardHeaders {
		if vals := client.Values(name); len(vals) > 0 && plugin.ForwardableHeader(name) {
			h[http.CanonicalHeaderKey(name)] = slices.Clone(vals)
		}
	}
	for k, v := range r.Config.Headers {
		h.Set(k, v)
	}
	h.Set("User-Agent", userAgent)
	return h
}

// SetRawAuth writes the channel's credentials as the route declares.
func (r *Runtime) SetRawAuth(route *plugin.RawRoute, h http.Header) {
	switch {
	case route.Auth == plugin.AuthNone: // the route's request handler signs
	case route.Auth != "":
		r.setAuth(h, route.Auth)
	case r.Type == TypeAnthropic:
		apiKey, bearer := r.anthropicAuth()
		if apiKey {
			h.Set("X-Api-Key", r.APIKey)
		}
		if bearer {
			h.Set("Authorization", "Bearer "+r.APIKey)
		}
	default:
		h.Set("Authorization", "Bearer "+r.APIKey)
	}
}

// RouteProvider is a channel serving a raw route with its own declaration.
type RouteProvider struct {
	RT    *Runtime
	Route *plugin.RawRoute
}

// RouteEntry is one address with every channel that serves it.
type RouteEntry struct {
	// Route is the first provider's declaration: every provider agrees with
	// it on the address, model, stream and task fields.
	Route     *plugin.RawRoute
	Providers []RouteProvider
}

// Provider returns the declaration of a channel (nil = not a provider).
func (e *RouteEntry) Provider(id uuid.UUID) *plugin.RawRoute {
	for _, p := range e.Providers {
		if p.RT.ID == id {
			return p.Route
		}
	}
	return nil
}

// RouteInfo describes one provider of a raw route for administrators.
type RouteInfo struct {
	Route  *plugin.RawRoute
	RT     *Runtime
	Reason string // "" = effective
}

type routeKey struct {
	method string
	segs   int
}

// RouteTable is an immutable table of raw routes.
type RouteTable struct {
	entries map[routeKey][]*RouteEntry // most specific template first
	infos   []RouteInfo
}

// Match finds the route serving a request (nil = none).
func (t *RouteTable) Match(method, escapedPath string) *RouteEntry {
	if t == nil || len(t.entries) == 0 {
		return nil
	}
	segs, ok := plugin.SplitPath(escapedPath)
	if !ok {
		return nil
	}
	for _, e := range t.entries[routeKey{method, len(segs)}] {
		if _, ok := e.Route.Client.Match(segs); ok {
			return e
		}
	}
	return nil
}

// Infos lists every declared raw route of the enabled channels.
func (t *RouteTable) Infos() []RouteInfo {
	if t == nil {
		return nil
	}
	return t.infos
}

// effective returns the plugin versions currently serving each channel.
func (t *RouteTable) effective() map[uuid.UUID]uuid.UUID {
	out := map[uuid.UUID]uuid.UUID{}
	for _, i := range t.Infos() {
		if i.Reason == "" {
			out[i.RT.ID] = i.RT.Plugin.VersionID
		}
	}
	return out
}

// buildRoutes builds the table. Declarations already in effect in prev win
// over newer ones that contradict them, whatever the channel order.
func buildRoutes(all []*Runtime, prev *RouteTable, enabled func(*Runtime) bool) *RouteTable {
	t := &RouteTable{entries: map[routeKey][]*RouteEntry{}}
	kept := prev.effective()
	var first, rest []*Runtime
	for _, rt := range all {
		if len(rt.raw) == 0 || !enabled(rt) {
			continue
		}
		if v, ok := kept[rt.ID]; ok && v == rt.Plugin.VersionID {
			first = append(first, rt)
		} else {
			rest = append(rest, rt)
		}
	}
	byKey := map[string]*RouteEntry{}
	for _, rt := range append(first, rest...) {
		for _, route := range rt.raw {
			info := RouteInfo{Route: route, RT: rt}
			k := routeKey{route.Method, route.Client.Len()}
			switch {
			case !rt.platform:
				info.Reason = RouteNotPlatform
			case slices.ContainsFunc(t.entries[k], func(e *RouteEntry) bool { return plugin.Conflict(e.Route, route) != "" }):
				info.Reason = RouteConflict
			default:
				e := byKey[route.Key()]
				if e == nil {
					e = &RouteEntry{Route: route}
					byKey[route.Key()] = e
					t.entries[k] = append(t.entries[k], e)
				}
				e.Providers = append(e.Providers, RouteProvider{RT: rt, Route: route})
			}
			t.infos = append(t.infos, info)
		}
	}
	for _, list := range t.entries {
		slices.SortStableFunc(list, func(a, b *RouteEntry) int { return b.Route.Client.Compare(a.Route.Client) })
	}
	return t
}

// setRaw compiles the plugin's raw routes (validated when published).
func (r *Runtime) setRaw() error {
	if r.Plugin == nil || r.Plugin.Manifest == nil {
		return nil
	}
	for _, d := range r.Plugin.Manifest.RawRoutes() {
		c, err := plugin.CompileRaw(d)
		if err != nil {
			return err
		}
		r.raw = append(r.raw, c)
	}
	return nil
}

// Routes returns the current raw route table.
func (g *Registry) Routes() *RouteTable { return g.routes.Load() }

// RouteCandidates is Candidates restricted to the providers of a raw route.
// It uses the runtimes of the entry, so a request keeps the declarations it
// was matched with while channels change.
func (g *Registry) RouteCandidates(e *RouteEntry, userID uuid.UUID, model string, allowed []uuid.UUID) []*Runtime {
	var out []*Runtime
	for _, p := range e.Providers {
		rt := p.RT
		if _, ok := rt.upstream[model]; !ok || (rt.HostingFor(model) == nil && !rt.UsableBy(userID)) || !g.pluginEnabled(rt) {
			continue
		}
		if len(allowed) > 0 && !slices.Contains(allowed, rt.ID) {
			continue
		}
		out = append(out, rt)
	}
	slices.SortStableFunc(out, func(a, b *Runtime) int { return b.Priority - a.Priority })
	return out
}

// CheckRoutes reports a conflict between the manifest's raw routes and those
// of the enabled platform channels accepted by other.
func (g *Registry) CheckRoutes(m *plugin.Manifest, other func(*Runtime) bool) error {
	raws := m.RawRoutes()
	if len(raws) == 0 {
		return nil
	}
	type conflict struct {
		Route   string `json:"route"`
		With    string `json:"with"`
		Plugin  string `json:"plugin"`
		Version string `json:"version"`
		Reason  string `json:"reason"`
	}
	var found []conflict
	seen := map[conflict]bool{}
	for _, d := range raws {
		c, err := plugin.CompileRaw(d)
		if err != nil {
			return apperr.Validation("插件路由无效："+err.Error(), nil)
		}
		for _, rt := range g.Active() {
			if len(rt.raw) == 0 || !rt.platform || !other(rt) { // no raw routes: maybe no plugin at all
				continue
			}
			for _, o := range rt.raw {
				if why := plugin.Conflict(c, o); why != "" {
					x := conflict{Route: c.Method + " " + c.Path, With: o.Method + " " + o.Path, Plugin: rt.Plugin.Key, Version: rt.Plugin.Version, Reason: why}
					if !seen[x] {
						seen[x] = true
						found = append(found, x)
					}
				}
			}
		}
	}
	if len(found) == 0 {
		return nil
	}
	f := found[0]
	return &apperr.Error{Kind: apperr.KindConflict, Code: "plugin_route_conflict",
		Message: "路由 " + f.Route + " 与已启用的插件 " + f.Plugin + "@" + f.Version + " 冲突：" + f.Reason,
		Details: map[string]any{"conflicts": found}}
}

// warnConflicts logs routes that stopped being served by a reload (reloads
// are frequent: an unchanged conflict is not repeated).
func (g *Registry) warnConflicts(prev, next *RouteTable) {
	known := map[string]bool{}
	id := func(i RouteInfo) string { return i.RT.ID.String() + i.RT.Plugin.VersionID.String() + i.Route.Key() }
	for _, i := range prev.Infos() {
		if i.Reason == RouteConflict {
			known[id(i)] = true
		}
	}
	for _, i := range next.Infos() {
		if i.Reason == RouteConflict && !known[id(i)] {
			g.log.Warn("plugin route not served: conflicts with a route already in effect", "channel_id", i.RT.ID,
				"plugin", i.RT.Plugin.Key, "version", i.RT.Plugin.Version, "route", i.Route.Method+" "+i.Route.Path)
		}
	}
}

// checkRoutes validates a channel against its plugin's routes before saving.
func (s *Service) checkRoutes(c *Channel, l *plugin.Loaded, owner identity.Role) error {
	if l == nil || l.Builtin {
		return nil
	}
	if native, declared := l.Manifest.NativeRoutes(); declared && !slices.ContainsFunc(native, func(n plugin.NativeRoute) bool { return n.Dialect == protocol.OpenAIResponses }) {
		for _, m := range c.Models {
			if m.UpstreamProtocol == "responses" {
				return apperr.Validation("参数校验失败", map[string]any{"models": "模型 " + m.Model + "：插件没有声明 openai.responses，不能指定该上游协议"})
			}
		}
	}
	if c.Status != "enabled" || !IsPlatformRole(owner) {
		return nil
	}
	return s.reg.CheckRoutes(l.Manifest, func(rt *Runtime) bool { return rt.ID != c.ID })
}
