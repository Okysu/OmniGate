package gateway

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/google/uuid"

	"omnigate/internal/channel"
	"omnigate/internal/platform/netguard"
	"omnigate/internal/plugin"
	"omnigate/internal/plugin/engine"
	"omnigate/internal/protocol"
	"omnigate/internal/requestlog"
	"omnigate/internal/routing"
)

// Raw plugin routes: pass-through endpoints declared by plugins
// (docs/contracts/plugin-routes.md §3–§8). JavaScript runs only in the stages
// a route's handler declares (plugin-route-handlers.md).

// dialectRaw is the inbound name of raw routes in logs and control events.
const dialectRaw = plugin.BaseRaw

// rawState is the raw part of a request.
type rawState struct {
	entry *channel.RouteEntry
	path  []string // decoded path segments
	// task is set for lookups: the request goes to the task's channel, is not
	// billed and does not count for channel health.
	task *Task
	// final is set by a failed attempt after which no other attempt may run.
	final bool
}

func (g *Gateway) rawEntry(ctx context.Context, method, path string) *channel.RouteEntry {
	e := g.reg.Routes().Match(method, path)
	if e == nil || g.opts.PluginRoutes == nil || !g.opts.PluginRoutes(ctx) {
		return nil
	}
	return e
}

// PluginRoute returns the handler of the raw route serving r (nil = none).
// For CORS preflights it matches the method the browser asks about.
func (g *Gateway) PluginRoute(r *http.Request) http.Handler {
	method := r.Method
	if method == http.MethodOptions {
		method = r.Header.Get("Access-Control-Request-Method")
	}
	e := g.rawEntry(r.Context(), method, r.URL.EscapedPath())
	if e == nil {
		return nil
	}
	if r.Method != method {
		return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusNoContent) })
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { g.handleRaw(w, r, e) })
}

func (g *Gateway) handleRaw(w http.ResponseWriter, r *http.Request, e *channel.RouteEntry) {
	segs, _ := plugin.SplitPath(r.URL.EscapedPath())
	g.run(w, r, dialectRaw, dialectFor(r), func(r *http.Request, st *reqState) *protocol.GatewayError {
		st.raw = &rawState{entry: e, path: segs}
		// Statistics group by path: task ids and models stay out of it.
		st.entry.Path = e.Route.Path
		return g.serve(w, r, st)
	})
}

// readRaw reads the parts of the request that do not depend on the channel.
func (g *Gateway) readRaw(w http.ResponseWriter, r *http.Request, st *reqState) *protocol.GatewayError {
	route := st.raw.entry.Route
	st.info.Stream = route.Stream == plugin.StreamAlways
	if r.Method == http.MethodPost {
		body, gerr := g.readBody(w, r, st)
		if gerr != nil {
			return gerr
		}
		if len(body) > 0 {
			if ct, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); ct != "application/json" {
				e := protocol.NewError(protocol.ErrInvalidRequest, "this endpoint accepts application/json only")
				e.Status = http.StatusUnsupportedMediaType
				return e
			}
			if !json.Valid(body) {
				return protocol.NewError(protocol.ErrInvalidRequest, "request body is not valid JSON")
			}
		}
		st.body = body
	}
	if strings.HasPrefix(route.Stream, "/") {
		raw, gerr := bodyValue(st.body, route.Stream)
		if gerr != nil {
			return gerr
		}
		if s := string(raw); s != "" && s != "null" && s != "true" && s != "false" {
			return protocol.NewError(protocol.ErrInvalidRequest, fieldName(route.Stream)+" must be a boolean")
		}
		st.info.Stream = string(raw) == "true"
	}
	if t := route.Task; t != nil && t.Lookup != "" {
		params, _ := route.Client.Match(st.raw.path)
		return g.findTask(r, st, t.Kind, params[t.Lookup])
	}
	switch {
	case route.FixedModel() != "":
		st.info.Model = route.FixedModel()
	case route.ModelParam() != "":
		params, _ := route.Client.Match(st.raw.path)
		st.info.Model = params[route.ModelParam()]
	default:
		raw, gerr := bodyValue(st.body, route.ModelPointer())
		if gerr != nil {
			return gerr
		}
		if json.Unmarshal(raw, &st.info.Model) != nil || st.info.Model == "" {
			return protocol.NewError(protocol.ErrInvalidRequest, fieldName(route.ModelPointer())+" is required")
		}
	}
	return nil
}

// fieldName renders a pointer for client messages ("/input/model" → "input.model").
func fieldName(p string) string { return strings.Join(pointerTokens(p), ".") }

// bodyValue returns the JSON text at p (nil = absent).
func bodyValue(body []byte, p string) ([]byte, *protocol.GatewayError) {
	if len(body) == 0 {
		return nil, nil
	}
	start, end, ok, err := pointerRange(body, p)
	if err != nil {
		return nil, protocol.NewError(protocol.ErrInvalidRequest, "invalid request body: "+err.Error())
	}
	if !ok {
		return nil, nil
	}
	return body[start:end], nil
}

// controlBody builds the text request control screens: every location any
// provider of the address declares, so the result does not depend on the
// channel tried first.
func (st *reqState) rawControlBody() ([]byte, *protocol.GatewayError) {
	if st.controlBody != nil {
		return st.controlBody, nil
	}
	var texts, seen []string
	for _, p := range st.raw.entry.Providers {
		if p.Route.Text == nil {
			continue
		}
		for _, ptr := range *p.Route.Text {
			if slices.Contains(seen, ptr) {
				continue
			}
			seen = append(seen, ptr)
			raw, gerr := bodyValue(st.body, ptr)
			if gerr != nil {
				return nil, gerr
			}
			texts = collectText(raw, texts)
		}
	}
	b, err := json.Marshal(map[string]any{"messages": []any{map[string]string{"role": "user", "content": strings.Join(texts, "\n")}}})
	if err != nil {
		return nil, protocol.NewError(protocol.ErrInternal, "internal error")
	}
	st.controlBody = b
	return b, nil
}

// rawUnscreened reports a declared lack of text on a channel under control:
// such a request must not bypass moderation silently.
func (g *Gateway) rawUnscreened(r *http.Request, st *reqState, rt *channel.Runtime) *protocol.GatewayError {
	route := st.raw.entry.Provider(rt.ID)
	if route == nil || route.Text == nil || len(*route.Text) > 0 {
		return nil
	}
	in, err := g.opts.Control.InScope(r.Context(), rt.ID, st.info.Model)
	if err != nil {
		g.log.ErrorContext(r.Context(), "request control failed", "err", err)
		return protocol.NewError(protocol.ErrInternal, "request control could not be recorded")
	}
	if !in {
		return nil
	}
	return protocol.NewError(protocol.ErrModerationUnsupported, "this endpoint cannot be moderated and is not available for this model")
}

// findTask resolves a lookup to the task's channel. Unknown tasks, tasks of
// other users and models the key may not use are indistinguishable.
func (g *Gateway) findTask(r *http.Request, st *reqState, kind, id string) *protocol.GatewayError {
	missing := protocol.NewError(protocol.ErrModelNotFound, "task not found")
	if g.opts.Tasks == nil || id == "" {
		return missing
	}
	t, err := g.opts.Tasks.Find(r.Context(), st.auth.UserID, kind, id, time.Now())
	if err != nil {
		g.log.ErrorContext(r.Context(), "task lookup failed", "err", err)
		return protocol.NewError(protocol.ErrInternal, "internal error")
	}
	policy := st.auth.Key.Policy
	if t == nil || !policy.AllowsModel(t.Model) || (len(policy.AllowedChannels) > 0 && !slices.Contains(policy.AllowedChannels, t.ChannelID)) {
		return missing
	}
	st.info.Model, st.raw.task = t.Model, t
	return nil
}

// serveTask forwards a lookup to the channel that created the task.
func (g *Gateway) serveTask(w http.ResponseWriter, r *http.Request, st *reqState) *protocol.GatewayError {
	st.limited = true
	if gerr := g.checkRequestLimits(r, st); gerr != nil {
		return gerr
	}
	id := st.raw.task.ChannelID
	i := slices.IndexFunc(st.raw.entry.Providers, func(p channel.RouteProvider) bool { return p.RT.ID == id })
	if i < 0 || !g.reg.Serving(id) {
		e := protocol.NewError(protocol.ErrUpstreamUnavailable, "the channel that created this task is no longer available")
		e.Status = http.StatusServiceUnavailable
		return e
	}
	rt := st.raw.entry.Providers[i].RT
	gerr, _ := g.attemptRaw(w, r, st, rt, rt.TierFor(st.auth.UserID))
	return gerr
}

// estimate keeps the parts of a balance hold the route's usage can charge.
func (s *rawState) estimate(est protocol.Usage) protocol.Usage {
	u := s.entry.Route.Usage
	if u == nil || u.PerRequest {
		return protocol.Usage{}
	}
	if u.Fields["input"] == nil && u.Fields["inputTotal"] == nil {
		est.Input = 0
	}
	if u.Fields["images"] != nil {
		est.Images = 1
	}
	return est
}

// rawTarget builds the upstream URL and body for one channel.
func (st *reqState) rawTarget(r *http.Request, rt *channel.Runtime, route *plugin.RawRoute, upstreamModel string) (string, []byte, error) {
	params, _ := route.Client.Match(st.raw.path)
	if route.Model != "" {
		params["model"] = upstreamModel
	}
	path, err := route.Upstream.Expand(params)
	if err != nil {
		return "", nil, err
	}
	target := rt.BaseURL + path
	if len(route.Query) > 0 {
		in, out := r.URL.Query(), url.Values{}
		for _, k := range route.Query {
			if v, ok := in[k]; ok {
				out[k] = v
			}
		}
		if len(out) > 0 {
			target += "?" + out.Encode()
		}
	}
	body := st.body
	if p := route.ModelPointer(); p != "" {
		start, end, ok, err := pointerRange(body, p)
		if err != nil || !ok {
			return "", nil, errors.New("model is missing")
		}
		name, _ := json.Marshal(upstreamModel)
		body = slices.Concat(body[:start], name, body[end:])
	}
	return target, body, nil
}

// rawCall is an upstream request ready to send.
type rawCall struct {
	url    string
	header http.Header
	body   []byte
	js     *plugin.RouteSession // nil without a handler
}

func (c *rawCall) close() {
	if c.js != nil {
		c.js.Close()
	}
}

// prepareRaw builds the upstream request for one channel, running the request
// stage. An *engine.Error means the plugin failed. The caller closes the call,
// also after an error.
func (g *Gateway) prepareRaw(ctx context.Context, r *http.Request, st *reqState, rt *channel.Runtime, route *plugin.RawRoute, upstreamModel string, env func() plugin.ChannelEnv) (*rawCall, error) {
	c := &rawCall{}
	var err error
	if c.url, c.body, err = st.rawTarget(r, rt, route, upstreamModel); err != nil {
		return c, err
	}
	c.header = rt.RawHeaders(route, r.Header, g.opts.UserAgent)
	if len(c.body) > 0 {
		c.header.Set("Content-Type", "application/json")
	}
	if route.Handler != nil {
		defer st.endStage(stagePlugin, time.Now())
		if c.js, err = rt.Plugin.NewRouteSession(ctx, env(), &route.Route); err != nil {
			return c, err
		}
	}
	if route.Handles(plugin.StageRequest) {
		params, _ := route.Client.Match(st.raw.path)
		in := plugin.RouteRequest{Method: r.Method, Path: strings.TrimPrefix(c.url, rt.BaseURL), Params: params, Headers: map[string]string{},
			Body: c.body, Model: upstreamModel, Stream: st.info.Stream}
		if len(c.body) == 0 {
			in.Body = nil
		}
		for k, v := range c.header {
			in.Headers[k] = strings.Join(v, ", ")
		}
		out, err := c.js.Request(ctx, in)
		if err != nil {
			return c, err
		}
		c.url, c.body, c.header = rt.BaseURL+out.Path, out.Body, http.Header{}
		for k, v := range out.Headers {
			c.header.Set(k, v)
		}
		if len(c.body) > 0 && c.header.Get("Content-Type") == "" {
			c.header.Set("Content-Type", "application/json")
		}
		if c.header.Get("User-Agent") == "" {
			c.header.Set("User-Agent", g.opts.UserAgent)
		}
	}
	rt.SetRawAuth(route, c.header)
	return c, nil
}

// attemptRaw is attempt for raw routes.
func (g *Gateway) attemptRaw(w http.ResponseWriter, r *http.Request, st *reqState, rt *channel.Runtime, tier channel.Tier) (*protocol.GatewayError, string) {
	lookup := st.raw.task != nil
	route := st.raw.entry.Provider(rt.ID)
	upstreamModel, mapped := rt.UpstreamModel(st.info.Model)
	if !mapped {
		upstreamModel = st.info.Model // a lookup after the mapping was removed
	}
	target := channel.Target{Channel: rt.ID, Model: st.info.Model}
	if !lookup {
		st.hosting = rt.HostingFor(st.info.Model)
	}
	att := requestlog.Attempt{ChannelID: rt.ID, ChannelName: rt.Name}
	attStart := time.Now()
	e := st.entry
	e.ChannelID, e.ChannelName, e.UpstreamModel = &rt.ID, &rt.Name, &upstreamModel
	e.ChannelTier, e.ServedModel = string(tier), st.info.Model
	defer func() {
		att.DurationMs = time.Since(attStart).Milliseconds()
		e.Attempts = append(e.Attempts, att)
	}()
	st.raw.final = false
	var connected atomic.Bool
	fail := func(ge *protocol.GatewayError, class string, health bool) (*protocol.GatewayError, string) {
		c := ge.Class
		att.ErrorClass = &c
		if att.StatusCode == 0 {
			att.StatusCode = ge.Status
		}
		// The upstream may have acted on the request (created a task, charged
		// for it): unless repeating is declared harmless, only failures that
		// prove it did not may move on to another channel.
		refused := class == routing.RetryAuthError || class == routing.RetryRateLimit
		st.raw.final = route.Retry != plugin.RetryAlways && connected.Load() && !refused
		switch {
		case lookup:
		case health:
			g.healthFailure(st, rt, ge, att.StatusCode)
		default:
			g.reg.Breaker.Release(target)
		}
		return ge, class
	}

	base := r.Context()
	creates := route.Task != nil && route.Task.Create != ""
	if creates {
		// A task may be created although the client hung up: it is still
		// recorded and charged.
		base = context.WithoutCancel(base)
	}
	if !creates {
		var stopBase func()
		base, stopBase = g.upstreamContext(r, st)
		defer stopBase()
	}
	ctx, cancel := context.WithCancelCause(base)
	defer cancel(nil)
	call, err := g.prepareRaw(ctx, r, st, rt, route, upstreamModel, func() plugin.ChannelEnv {
		return rt.PluginEnv(g.reg.HTTPFor(rt), g.opts.UserAgent)
	})
	defer call.close()
	if err != nil {
		var pe *engine.Error
		switch {
		case !errors.As(err, &pe):
			return fail(protocol.NewError(protocol.ErrInvalidRequest, "invalid request: "+err.Error()), "", false)
		case ctx.Err() != nil:
			return fail(protocol.NewError(protocol.ErrClientClosed, "client closed request"), "", false)
		}
		return fail(g.handlerFailed(st, rt, plugin.StageRequest, err), routing.RetryServerError, true)
	}
	trace := &httptrace.ClientTrace{GotConn: func(httptrace.GotConnInfo) { connected.Store(true) }}
	var rd io.Reader
	if len(call.body) > 0 {
		rd = bytes.NewReader(call.body)
	}
	req, err := http.NewRequestWithContext(httptrace.WithClientTrace(ctx, trace), r.Method, call.url, rd)
	if err != nil {
		return fail(protocol.NewError(protocol.ErrInternal, "failed to build upstream request"), "", false)
	}
	req.Header = call.header
	errHeaderTimeout := errors.New("upstream header timeout")
	stopTimer := rt.HeaderTimer(func() { cancel(errHeaderTimeout) })
	headerStart := time.Now()
	resp, err := g.reg.Do(rt, req)
	st.endStage(stageHeaders, headerStart)
	stopTimer()
	if err != nil {
		switch {
		case errors.Is(context.Cause(ctx), errHeaderTimeout):
			return fail(protocol.NewError(protocol.ErrUpstreamTimeout, fmt.Sprintf("upstream did not respond within %s", rt.Timeout())), routing.RetryTimeout, true)
		case r.Context().Err() != nil && !creates:
			return fail(protocol.NewError(protocol.ErrClientClosed, "client closed request"), "", false)
		case errors.Is(err, netguard.ErrBlocked):
			return fail(protocol.NewError(protocol.ErrUpstreamUnavailable, "upstream address blocked by network policy"), routing.RetryNetwork, true)
		}
		return fail(protocol.NewError(protocol.ErrUpstreamUnavailable, "upstream connection failed"), routing.RetryNetwork, true)
	}
	defer resp.Body.Close()
	connected.Store(true)
	att.StatusCode = resp.StatusCode
	firstByte := time.Since(attStart)
	if resp.StatusCode >= 300 {
		if resp.StatusCode == http.StatusUnauthorized || resp.StatusCode == http.StatusForbidden {
			g.reg.ReportAuthFailure(rt.ID, resp.StatusCode)
		}
		st.retryAfter = parseRetryAfter(resp.Header.Get("Retry-After"))
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
		ge, class, health := classifyUpstream(resp.StatusCode, raw)
		return fail(ge, class, health)
	}
	gerr, class := g.rawResponse(ctx, w, r, st, rt, route, call.js, resp, fail)
	if gerr == nil {
		st.upstreamTTFB = firstByte
		if !lookup {
			g.latency.Observe(rt.ID, st.info.Model, firstByte)
		}
	}
	return gerr, class
}

// handlerFailed logs a failed handler stage and returns the client's error.
func (g *Gateway) handlerFailed(st *reqState, rt *channel.Runtime, stage string, err error) *protocol.GatewayError {
	g.log.Warn("plugin route handler failed", "request_id", st.entry.RequestID, "channel_id", rt.ID, "plugin", rt.Plugin.Key,
		"route", st.raw.entry.Route.Path, "stage", stage, "err", err)
	return pluginError(err)
}

// rawContentType checks an upstream response type against the allowlist:
// nothing a browser would run or render as a page on the console's origin.
func rawContentType(ct string) (media string, ok bool) {
	media, _, err := mime.ParseMediaType(ct)
	if err != nil {
		return "", false
	}
	switch media {
	case "application/json", "text/event-stream", "application/octet-stream":
		return media, true
	}
	kind, sub, _ := strings.Cut(media, "/")
	return media, (kind == "audio" || kind == "video" || kind == "image" && !strings.HasPrefix(sub, "svg")) && !strings.Contains(sub, "xml")
}

// writeRawHeaders sends the response head; only the listed upstream headers pass.
func (st *reqState) writeRawHeaders(w http.ResponseWriter, resp *http.Response, length int64) {
	h := w.Header()
	for _, k := range []string{"Content-Type", "Content-Disposition", "Retry-After"} {
		if v := resp.Header.Get(k); v != "" {
			h.Set(k, v)
		}
	}
	if length >= 0 && resp.StatusCode != http.StatusNoContent {
		h.Set("Content-Length", strconv.FormatInt(length, 10))
	}
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Content-Security-Policy", "default-src 'none'; sandbox")
	if len(st.warnings) > 0 {
		v := strings.Join(st.warnings, ",")
		h.Set("X-OmniGate-Compat-Warnings", v)
		st.entry.CompatWarnings = &v
	}
	if strings.HasPrefix(resp.Header.Get("Content-Type"), "text/event-stream") {
		h.Set("Cache-Control", "no-cache")
		h.Set("X-Accel-Buffering", "no")
	}
	w.WriteHeader(resp.StatusCode)
	st.written = true
}

// rawUsage reads the declared usage locations. In a stream every location
// keeps the last value reported.
type rawUsage struct {
	decl   *plugin.RouteUsage
	last   map[string]int64
	needle [][]byte
}

func newRawUsage(decl *plugin.RouteUsage) *rawUsage {
	u := &rawUsage{decl: decl, last: map[string]int64{}}
	if decl != nil {
		for _, ps := range decl.Fields {
			for _, p := range ps {
				t := pointerTokens(p)
				u.needle = append(u.needle, []byte(t[len(t)-1]))
			}
		}
	}
	return u
}

func (u *rawUsage) observe(data []byte) {
	// Most stream events carry no usage: do not decode them.
	if !slices.ContainsFunc(u.needle, func(n []byte) bool { return bytes.Contains(data, n) }) {
		return
	}
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	var doc any
	if dec.Decode(&doc) != nil {
		return
	}
	for _, ps := range u.decl.Fields {
		for _, p := range ps {
			if n, ok := count(lookup(doc, p)); ok {
				u.last[p] = n
			}
		}
	}
}

// usage returns the normalized usage; ok is false when none was reported.
func (u *rawUsage) usage() (out protocol.Usage, ok bool) {
	if u.decl == nil || u.decl.PerRequest {
		return protocol.Usage{}, true
	}
	if len(u.last) == 0 {
		return protocol.Usage{Estimated: true}, false
	}
	sum := func(k string) (n int64) {
		for _, p := range u.decl.Fields[k] {
			n += u.last[p]
		}
		return n
	}
	out = protocol.Usage{Input: sum("input"), Output: sum("output"), CacheRead: sum("cacheRead"), CacheWrite: sum("cacheWrite"),
		Images: sum("images"), AudioSeconds: sum("audioSeconds"), Characters: sum("characters")}
	if u.decl.Fields["inputTotal"] != nil {
		out.Input = max(sum("inputTotal")-out.CacheRead-out.CacheWrite, 0)
	}
	return out, true
}

// rawResponse forwards a successful upstream response.
func (g *Gateway) rawResponse(ctx context.Context, w http.ResponseWriter, r *http.Request, st *reqState, rt *channel.Runtime, route *plugin.RawRoute, js *plugin.RouteSession, resp *http.Response, fail failFunc) (*protocol.GatewayError, string) {
	media, ok := rawContentType(resp.Header.Get("Content-Type"))
	enc := resp.Header.Get("Content-Encoding")
	empty := resp.ContentLength == 0 || resp.StatusCode == http.StatusNoContent
	if !empty && !ok || enc != "" && !strings.EqualFold(enc, "identity") {
		return fail(protocol.NewError(protocol.ErrUpstreamInvalid, "upstream returned a response type that is not allowed"), routing.RetryServerError, true)
	}
	if empty {
		media = ""
	}
	// Abort if the upstream goes silent for StreamIdle.
	idle := time.AfterFunc(g.opts.StreamIdle, func() { resp.Body.Close() })
	defer idle.Stop()
	usage := newRawUsage(route.Usage)
	// flushed marks the first byte sent to the client.
	started := func() {
		t := st.markFirstByte()
		st.entry.TTFTMs = &t
	}
	var streamErr *protocol.GatewayError
	streamClass := routing.RetryNetwork
	broken := func(err error) *protocol.GatewayError {
		if r.Context().Err() != nil {
			return protocol.NewError(protocol.ErrClientClosed, "client closed request")
		}
		return protocol.NewError(protocol.ErrUpstreamInvalid, "upstream response interrupted")
	}
	flusher, _ := w.(http.Flusher)
	dirty := false
	send := func(b []byte) bool {
		if _, err := w.Write(b); err != nil {
			streamErr = protocol.NewError(protocol.ErrClientClosed, "client closed request")
			return false
		}
		dirty = true
		return true
	}
	flush := func() {
		if dirty && flusher != nil {
			flusher.Flush()
		}
		dirty = false
	}
	switch {
	case media == "application/json" || media == "" || route.Task != nil && route.Task.Create != "":
		raw, err := io.ReadAll(io.LimitReader(resp.Body, g.opts.MaxRespBytes+1))
		if err != nil {
			return fail(broken(err), routing.RetryNetwork, r.Context().Err() == nil)
		}
		if int64(len(raw)) > g.opts.MaxRespBytes {
			return fail(protocol.NewError(protocol.ErrUpstreamInvalid, "upstream response too large"), "", false)
		}
		usage.observe(raw)
		if t := route.Task; t != nil && t.Create != "" {
			g.saveTask(r, st, rt, t, raw)
		}
		if media == "application/json" && len(raw) > 0 && route.Handles(plugin.StageResponse) {
			jsStart := time.Now()
			out, err := js.Response(ctx, resp.StatusCode, resp.Header, raw)
			st.endStage(stagePlugin, jsStart)
			if err != nil {
				if ctx.Err() != nil {
					return fail(protocol.NewError(protocol.ErrClientClosed, "client closed request"), "", false)
				}
				return fail(g.handlerFailed(st, rt, plugin.StageResponse, err), routing.RetryServerError, true)
			}
			raw = out
		}
		st.writeRawHeaders(w, resp, int64(len(raw)))
		started()
		_, _ = w.Write(raw) // complete upstream answer: billed even if the client left
	case media == "text/event-stream":
		reader := protocol.NewSSEReader(resp.Body)
		gone := false // the client hung up; the rest is read for its usage
		for {
			if !gone && !reader.Pending() {
				flush() // events that arrived together leave together
			}
			waitStart := st.beforeOutput()
			ev, err := reader.Next()
			st.endStage(stageStream, waitStart)
			if err != nil {
				if !errors.Is(err, io.EOF) {
					streamErr = broken(err)
				}
				break
			}
			idle.Reset(g.opts.StreamIdle)
			usage.observe(ev.Data)
			if st.drain > 0 && st.written && r.Context().Err() != nil {
				gone = true
			}
			if gone {
				continue
			}
			out := ev.Raw
			if route.Handles(plugin.StageEvent) && !ev.IsComment() {
				jsStart := st.beforeOutput()
				evs, err := js.Event(ctx, ev.Name, ev.Data)
				st.endStage(stagePlugin, jsStart)
				if err != nil {
					if ctx.Err() != nil {
						streamErr = protocol.NewError(protocol.ErrClientClosed, "client closed request")
					} else {
						streamErr, streamClass = g.handlerFailed(st, rt, plugin.StageEvent, err), routing.RetryServerError
					}
					break
				}
				if len(evs) == 0 {
					continue
				}
				out = nil
				for _, e := range evs {
					out = append(out, protocol.FormatEvent(e.Name, e.Data)...)
				}
			}
			if !st.written {
				st.writeRawHeaders(w, resp, -1)
				started()
				st.delivered.Store(true)
			}
			if !send(out) {
				if st.drain <= 0 {
					break
				}
				gone = true
			}
		}
		if gone {
			streamErr = protocol.NewError(protocol.ErrClientClosed, "client closed request")
		} else {
			flush()
		}
	default:
		buf := make([]byte, audioChunk)
		for {
			waitStart := st.beforeOutput()
			n, err := resp.Body.Read(buf)
			st.endStage(stageStream, waitStart)
			if n > 0 {
				idle.Reset(g.opts.StreamIdle)
				if !st.written {
					st.writeRawHeaders(w, resp, resp.ContentLength)
					started()
				}
				if !send(buf[:n]) {
					break
				}
				flush()
			}
			if err != nil {
				if !errors.Is(err, io.EOF) {
					streamErr = broken(err)
				}
				break
			}
		}
	}
	if !st.written {
		if streamErr != nil {
			closed := streamErr.Class == protocol.ErrClientClosed
			return fail(streamErr, streamClass, !closed)
		}
		st.writeRawHeaders(w, resp, -1) // an empty stream
	}
	if st.raw.task == nil {
		target := channel.Target{Channel: rt.ID, Model: st.info.Model}
		if streamErr != nil && streamErr.Class != protocol.ErrClientClosed {
			g.reg.Breaker.Failure(target, channel.FailTransient, streamErr.Message, 0)
		} else {
			g.reg.Breaker.Success(target)
		}
	}
	st.entry.StatusCode = resp.StatusCode
	if streamErr != nil {
		c, m := streamErr.Class, streamErr.Message
		st.entry.ErrorClass, st.entry.ErrorMessage = &c, &m
		if c == protocol.ErrClientClosed {
			st.entry.StatusCode = 499
		} else {
			st.abort = true // the client must not take a truncated body for a complete one
		}
	}
	u, reported := usage.usage()
	st.entry.Usage = u
	if !reported && streamErr == nil {
		g.log.Warn("upstream response without usage: only the per-request price applies", "request_id", st.entry.RequestID,
			"channel", rt.Name, "model", st.info.Model, "route", route.Path)
	}
	return nil, ""
}

// saveTask records who owns a created task. The upstream already created it,
// so a failure is reported to the client as a warning, not as an error.
func (g *Gateway) saveTask(r *http.Request, st *reqState, rt *channel.Runtime, decl *plugin.RouteTask, raw []byte) {
	var id string
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	var doc any
	if dec.Decode(&doc) == nil {
		switch v := lookup(doc, decl.Create).(type) {
		case string:
			id = v
		case json.Number:
			id = v.String()
		}
	}
	err := errors.New("response carries no usable task id")
	if id != "" && len(id) <= maxTaskID && g.opts.Tasks != nil {
		now := time.Now()
		t := Task{ID: uuid.Must(uuid.NewV7()), UserID: st.auth.UserID, KeyID: st.auth.Key.ID, ChannelID: rt.ID, Kind: decl.Kind, ExternalID: id,
			Model: st.info.Model, CreatedAt: now, ExpiresAt: now.Add(taskRetention)}
		var moved bool
		for range 2 {
			ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), 5*time.Second)
			moved, err = g.opts.Tasks.Save(ctx, t)
			cancel()
			if err == nil {
				break
			}
		}
		if moved {
			g.log.Warn("task id reused on another channel: the newer channel is kept", "request_id", st.entry.RequestID, "channel", rt.Name, "kind", decl.Kind)
		}
	}
	if err != nil {
		g.log.Error("task not tracked", "request_id", st.entry.RequestID, "channel", rt.Name, "kind", decl.Kind, "err", err)
		st.warnings = append(st.warnings, "task_not_tracked")
	}
}
