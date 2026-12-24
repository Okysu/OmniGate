package gateway

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"omnigate/internal/apperr"
	"omnigate/internal/channel"
	"omnigate/internal/identity"
	"omnigate/internal/keys"
	"omnigate/internal/plugin"
	"omnigate/internal/plugin/engine"
	"omnigate/internal/requestlog"
)

// Dry runs of raw plugin routes (docs/contracts/plugin-route-handlers.md §6).

// DryRunRequest is the client request to try.
type DryRunRequest struct {
	Method  string            `json:"method"`
	Path    string            `json:"path"` // with the query
	Headers map[string]string `json:"headers"`
	Body    json.RawMessage   `json:"body"`
}

// DryRunResult is what the gateway would do with it.
type DryRunResult struct {
	Enabled bool   `json:"enabled"` // gateway.pluginRoutesEnabled
	Method  string `json:"method"`
	Path    string `json:"path"` // the matched template
	Model   string `json:"model"`
	Stream  bool   `json:"stream"`
	// ControlText is what request control screens (nil = not screened).
	ControlText *string            `json:"controlText"`
	Candidates  []*DryRunCandidate `json:"candidates"`
}

// DryRunCandidate is the upstream request of one channel, in attempt order.
type DryRunCandidate struct {
	ChannelID     uuid.UUID         `json:"channelId"`
	ChannelName   string            `json:"channelName"`
	Plugin        string            `json:"plugin"`
	PluginVersion string            `json:"pluginVersion"`
	Breaker       string            `json:"breaker"`
	Method        string            `json:"method"`
	URL           string            `json:"url"`
	Headers       map[string]string `json:"headers"`
	Body          json.RawMessage   `json:"body"`
	Logs          []engine.LogLine  `json:"logs"`
	Error         *string           `json:"error"`
}

// dryRunHidden replaces credentials and configured header values.
const dryRunHidden = "[hidden]"

const dryRunCandidates = 20

type discardWriter struct{ h http.Header }

func (d discardWriter) Header() http.Header         { return d.h }
func (d discardWriter) Write(b []byte) (int, error) { return len(b), nil }
func (d discardWriter) WriteHeader(int)             {}

// DryRun matches, reads and rewrites a request exactly like handleRaw, without
// contacting an upstream and without side effects.
func (g *Gateway) DryRun(ctx context.Context, userID uuid.UUID, role identity.Role, in DryRunRequest) (*DryRunResult, error) {
	invalid := func(msg string) error { return apperr.Validation(msg, nil) }
	u, err := url.Parse(in.Path)
	if err != nil || u.Host != "" || u.Scheme != "" || !strings.HasPrefix(in.Path, "/") {
		return nil, invalid("path 必须是以 / 开头的地址")
	}
	method := strings.ToUpper(in.Method)
	e := g.reg.Routes().Match(method, u.EscapedPath())
	if e == nil {
		return nil, invalid("没有插件路由匹配 " + method + " " + u.Path)
	}
	body := []byte(in.Body)
	if string(bytes.TrimSpace(body)) == "null" {
		body = nil
	}
	r, err := http.NewRequestWithContext(ctx, method, in.Path, bytes.NewReader(body))
	if err != nil {
		return nil, invalid("请求无效")
	}
	for k, v := range in.Headers {
		r.Header.Set(k, v)
	}
	if len(body) > 0 && r.Header.Get("Content-Type") == "" {
		r.Header.Set("Content-Type", "application/json")
	}
	segs, _ := plugin.SplitPath(u.EscapedPath())
	st := &reqState{dialect: dialectRaw, start: time.Now(), entry: &requestlog.Entry{}, raw: &rawState{entry: e, path: segs},
		auth: &keys.Auth{Key: &keys.Key{}, UserID: userID, UserRole: role}}
	defer st.cleanup()
	if gerr := g.readRaw(discardWriter{http.Header{}}, r, st); gerr != nil {
		return nil, invalid("网关会拒绝该请求：" + gerr.Message)
	}
	out := &DryRunResult{Enabled: g.opts.PluginRoutes != nil && g.opts.PluginRoutes(ctx), Method: method, Path: e.Route.Path,
		Model: st.info.Model, Stream: st.info.Stream, Candidates: []*DryRunCandidate{}}
	if method == http.MethodPost {
		raw, gerr := st.rawControlBody()
		if gerr != nil {
			return nil, invalid("网关会拒绝该请求：" + gerr.Message)
		}
		var c struct {
			Messages []struct {
				Content string `json:"content"`
			} `json:"messages"`
		}
		_ = json.Unmarshal(raw, &c)
		out.ControlText = &c.Messages[0].Content
	}
	var rts []*channel.Runtime
	if t := st.raw.task; t != nil {
		for _, p := range e.Providers {
			if p.RT.ID == t.ChannelID && g.reg.Serving(p.RT.ID) {
				rts = append(rts, p.RT)
			}
		}
	} else {
		now := time.Now().UTC()
		rule := g.match(st.info.Model, role, now)
		usable, _ := tagCandidates(g.reg.RouteCandidates(e, userID, st.info.Model, nil), userID, st.info.Model, dialectRaw, rule)
		for _, c := range g.arrange(ctx, usable, rule, now, false) {
			rts = append(rts, c.rt)
		}
	}
	for _, rt := range rts[:min(len(rts), dryRunCandidates)] {
		out.Candidates = append(out.Candidates, g.dryRunChannel(ctx, r, st, rt))
	}
	return out, nil
}

func (g *Gateway) dryRunChannel(ctx context.Context, r *http.Request, st *reqState, live *channel.Runtime) *DryRunCandidate {
	// The copy knows no credentials, so none can reach the answer.
	rt := *live
	rt.APIKey, rt.PluginSecrets = dryRunHidden, maps.Clone(live.PluginSecrets)
	for k := range rt.PluginSecrets {
		rt.PluginSecrets[k] = dryRunHidden
	}
	rt.Config.Headers = maps.Clone(live.Config.Headers)
	for k := range rt.Config.Headers {
		rt.Config.Headers[k] = dryRunHidden
	}
	route := st.raw.entry.Provider(rt.ID)
	out := &DryRunCandidate{ChannelID: rt.ID, ChannelName: rt.Name, Plugin: rt.Plugin.Key, PluginVersion: rt.Plugin.Version,
		Breaker: g.reg.Breaker.State(rt.ID), Method: r.Method, Headers: map[string]string{}, Logs: []engine.LogLine{}}
	upstreamModel, mapped := rt.UpstreamModel(st.info.Model)
	if !mapped {
		upstreamModel = st.info.Model
	}
	call, err := g.prepareRaw(ctx, r, st, &rt, route, upstreamModel, func() plugin.ChannelEnv {
		env := rt.PluginEnv(nil, g.opts.UserAgent)
		env.DryRun = true
		return env
	})
	defer call.close()
	if call.js != nil {
		out.Logs = slices.Clone(call.js.Logs())
	}
	if err != nil {
		msg := err.Error()
		var pe *engine.Error
		if errors.As(err, &pe) {
			msg = pe.Message
		}
		out.Error = &msg
		return out
	}
	out.URL = call.url
	for k, v := range call.header {
		out.Headers[k] = strings.Join(v, ", ")
	}
	if len(call.body) > 0 {
		out.Body = call.body
	}
	return out
}
