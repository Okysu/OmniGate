package plugin

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"omnigate/internal/plugin/engine"
)

// Route handlers: JavaScript stages of a raw route
// (docs/contracts/plugin-route-handlers.md). Routes without a handler never
// start a runtime.

// Handler stages.
const (
	StageRequest  = "request"
	StageResponse = "response"
	StageEvent    = "event"
)

var handlerStages = []string{StageRequest, StageResponse, StageEvent}

var handlerNameRe = regexp.MustCompile(`^[a-zA-Z][a-zA-Z0-9_]{0,40}$`)

// AuthNone leaves upstream authentication to the route's request handler.
const AuthNone = "none"

// RouteHandler names the handler of a raw route and the stages it runs in.
type RouteHandler struct {
	Name string   `json:"name"`
	On   []string `json:"on"`
}

// Handles reports whether the route runs JavaScript in a stage.
func (r *Route) Handles(stage string) bool {
	return r.Handler != nil && slices.Contains(r.Handler.On, stage)
}

func (h *RouteHandler) validate(r Route, add func(string, ...any)) {
	if !handlerNameRe.MatchString(h.Name) {
		add("handler.name 无效（字母开头，只含字母、数字和下划线，最长 41 个字符）")
	}
	if len(h.On) == 0 {
		add("handler.on 至少需要一项（%s）", strings.Join(handlerStages, "、"))
	}
	for i, s := range h.On {
		if !slices.Contains(handlerStages, s) {
			add("handler.on 中的 %q 无效（%s）", s, strings.Join(handlerStages, "、"))
		} else if slices.Contains(h.On[:i], s) {
			add("handler.on 中的 %s 重复", s)
		}
	}
	if slices.Contains(h.On, StageEvent) && (r.Stream == StreamNever || r.Stream == "") {
		add("handler 的 event 只能用于流式路由")
	}
}

// checkHandlers returns the declared handler functions the code lacks.
func (m *Manifest) checkHandlers(has func(path ...string) bool) (missing []string) {
	for _, r := range m.Routes {
		if r.Handler == nil {
			continue
		}
		for _, s := range r.Handler.On {
			if f := "routes." + r.Handler.Name + "." + s; !has("routes", r.Handler.Name, s) && !slices.Contains(missing, f) {
				missing = append(missing, f)
			}
		}
	}
	return missing
}

// RouteSession runs the handler of one request in a pinned runtime, with a
// state object shared by its stages. It is not safe for concurrent use.
type RouteSession struct {
	name  string
	env   *engine.Env
	s     *engine.Session
	scale time.Duration
}

// NewRouteSession starts the handler of route for one request through ch.
func (l *Loaded) NewRouteSession(ctx context.Context, ch ChannelEnv, route *Route) (*RouteSession, error) {
	return l.newRouteSession(ctx, ch, route.Handler.Name, nil, 1)
}

func (l *Loaded) newRouteSession(ctx context.Context, ch ChannelEnv, name string, mocks []engine.MockFetch, scale time.Duration) (*RouteSession, error) {
	if l.prog == nil {
		return nil, &engine.Error{Kind: "missing", Message: "插件没有可执行的代码"}
	}
	env := l.env(ch, "", mocks)
	s, err := l.prog.NewSession(ctx, env, ProtocolBudget*scale)
	if err != nil {
		return nil, err
	}
	return &RouteSession{name: name, env: env, s: s, scale: scale}, nil
}

// Close releases the runtime.
func (rs *RouteSession) Close() { rs.s.Close() }

// Logs returns the lines the handler logged.
func (rs *RouteSession) Logs() []engine.LogLine { return rs.s.Logs() }

func (rs *RouteSession) call(ctx context.Context, stage string, timeout time.Duration, size int, arg any) (json.RawMessage, error) {
	return rs.s.Call(ctx, []string{"routes", rs.name, stage}, timeout*rs.scale, outputLimit(size), arg, engine.Stateful(rs.env.Context))
}

func badHandler(format string, a ...any) error {
	return &engine.Error{Kind: "output", Message: fmt.Sprintf(format, a...)}
}

// RouteRequest is the argument of a request handler.
type RouteRequest struct {
	Method string `json:"method"`
	// Path is relative to the channel's base URL and includes the query.
	Path    string            `json:"path"`
	Params  map[string]string `json:"params"`
	Headers map[string]string `json:"headers"`
	Body    json.RawMessage   `json:"body"` // nil = null
	Model   string            `json:"model"`
	Stream  bool              `json:"stream"`
}

// handlerHeaders may not be set by a handler: the transport manages them, or
// they carry the client's session.
var handlerHeaders = []string{
	"host", "content-length", "cookie", "connection", "transfer-encoding", "te", "trailer", "upgrade", "keep-alive",
	"proxy-authorization", "proxy-connection", "accept-encoding", "content-encoding", "expect",
}

// Request runs the request stage. Fields the handler omits keep the values of
// in; the result's header values carry the real secrets.
func (rs *RouteSession) Request(ctx context.Context, in RouteRequest) (RouteRequest, error) {
	out, _, err := rs.request(ctx, in)
	return out, err
}

// request also returns the handler's JSON result (editor tests show it).
func (rs *RouteSession) request(ctx context.Context, in RouteRequest) (RouteRequest, json.RawMessage, error) {
	raw, err := rs.call(ctx, StageRequest, HookTimeout, len(in.Body), in)
	if err != nil {
		return in, nil, err
	}
	if !isObject(raw) {
		return in, nil, badHandler("request 必须返回对象")
	}
	sub, err := rs.s.SubstituteHeaders(raw)
	if err != nil {
		return in, nil, err
	}
	var r struct {
		Path    *string           `json:"path"`
		Headers map[string]string `json:"headers"`
		Body    json.RawMessage   `json:"body"`
	}
	if err := json.Unmarshal(sub, &r); err != nil {
		return in, nil, badHandler("request 返回的 path 必须是字符串")
	}
	if r.Path != nil {
		if msg := badHandlerPath(*r.Path); msg != "" {
			return in, nil, badHandler("request 返回的 path %s", msg)
		}
		in.Path = *r.Path
	}
	if r.Headers != nil {
		in.Headers = map[string]string{}
		for k, v := range r.Headers {
			if !routeHeaderRe.MatchString(k) || strings.ContainsAny(v, "\r\n\x00") {
				return in, nil, badHandler("请求头 %q 无效", k)
			}
			if !slices.Contains(handlerHeaders, strings.ToLower(k)) {
				in.Headers[k] = v
			}
		}
	}
	if r.Body != nil {
		if in.Body = r.Body; string(bytes.TrimSpace(r.Body)) == "null" {
			in.Body = nil
		} else if in.Method == http.MethodGet {
			return in, nil, badHandler("GET 请求不能有 body")
		}
	}
	return in, raw, nil
}

func isObject(raw json.RawMessage) bool {
	b := bytes.TrimSpace(raw)
	return len(b) > 0 && b[0] == '{'
}

// badHandlerPath keeps a handler on the channel's base URL.
func badHandlerPath(p string) string {
	if !strings.HasPrefix(p, "/") || strings.HasPrefix(p, "//") || strings.ContainsAny(p, "\\#") {
		return "必须是以 / 开头的相对地址，不能包含主机"
	}
	u, err := url.Parse(p)
	if err != nil || u.Host != "" || u.Scheme != "" {
		return "无效"
	}
	for _, s := range strings.Split(u.Path, "/") {
		if s == "." || s == ".." {
			return "不能包含 . 或 .. 段"
		}
	}
	return ""
}

// Response runs the response stage on a successful JSON response and returns
// the new body.
func (rs *RouteSession) Response(ctx context.Context, status int, header http.Header, body []byte) (json.RawMessage, error) {
	if !json.Valid(body) {
		return nil, badHandler("上游响应不是合法的 JSON")
	}
	in := struct {
		Status  int               `json:"status"`
		Headers map[string]string `json:"headers"`
		Body    json.RawMessage   `json:"body"`
	}{status, NewUpstreamResponse(status, header, nil).Headers, body}
	raw, err := rs.call(ctx, StageResponse, ParseResponseTimeout(len(body)), len(body), in)
	if err != nil {
		return nil, err
	}
	var r struct {
		Body json.RawMessage `json:"body"`
	}
	if !isObject(raw) || json.Unmarshal(raw, &r) != nil || r.Body == nil {
		return nil, badHandler("response 必须返回 { body }")
	}
	return r.Body, nil
}

// RouteEvent is a server-sent event of a streaming handler.
type RouteEvent struct {
	Name string
	Data []byte
}

// Event runs the event stage; the result may be empty.
func (rs *RouteSession) Event(ctx context.Context, name string, data []byte) ([]RouteEvent, error) {
	raw, err := rs.call(ctx, StageEvent, HookTimeout, len(data), map[string]string{"event": name, "data": string(data)})
	if err != nil {
		return nil, err
	}
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || string(raw) == "null" {
		return nil, nil
	}
	type event struct {
		Event string          `json:"event"`
		Data  json.RawMessage `json:"data"`
	}
	var list []event
	if raw[0] == '[' {
		err = json.Unmarshal(raw, &list)
	} else {
		list = make([]event, 1)
		err = json.Unmarshal(raw, &list[0])
	}
	if err != nil {
		return nil, badHandler("event 必须返回事件、事件数组或 null")
	}
	out := make([]RouteEvent, len(list))
	for i, e := range list {
		if strings.ContainsAny(e.Event, "\r\n\x00") {
			return nil, badHandler("事件名不能包含换行")
		}
		if e.Data == nil {
			return nil, badHandler("事件缺少 data")
		}
		out[i] = RouteEvent{Name: e.Event, Data: e.Data}
		var s string
		if json.Unmarshal(e.Data, &s) == nil && e.Data[0] == '"' {
			out[i].Data = []byte(strings.ReplaceAll(strings.ReplaceAll(s, "\r\n", "\n"), "\r", "\n"))
		}
	}
	return out, nil
}

// runRouteTest runs an editor test case of a route handler.
func (l *Loaded) runRouteTest(ctx context.Context, ch ChannelEnv, mocks []engine.MockFetch, tc TestCase, out *TestResult) (invalid string, err error) {
	if !slices.ContainsFunc(l.Manifest.Routes, func(r Route) bool {
		return r.Handler != nil && r.Handler.Name == tc.Route && slices.Contains(r.Handler.On, tc.Stage)
	}) {
		return fmt.Sprintf("没有路由声明处理函数 %s 的 %s 环节", tc.Route, tc.Stage), nil
	}
	rs, err := l.newRouteSession(ctx, ch, tc.Route, mocks, testScale)
	if err != nil {
		return "", err
	}
	defer func() {
		out.Logs, out.Fetches, out.DurationMs = rs.s.Logs(), rs.s.Fetches(), rs.s.Used().Milliseconds()
		rs.Close()
	}()
	switch tc.Stage {
	case StageRequest:
		in := RouteRequest{Method: http.MethodPost, Path: "/", Params: map[string]string{}, Headers: map[string]string{}}
		if len(tc.Request) == 0 || json.Unmarshal(tc.Request, &in) != nil {
			return "request 环节的用例需要 request", nil
		}
		_, out.Output, err = rs.request(ctx, in)
	case StageResponse:
		if tc.Response == nil {
			return "response 环节的用例需要 response", nil
		}
		res := tc.Response.upstream()
		h := http.Header{}
		for k, v := range res.Headers {
			h.Set(k, v)
		}
		var body json.RawMessage
		if body, err = rs.Response(ctx, res.Status, h, []byte(res.Body)); err == nil {
			out.Output, _ = json.Marshal(map[string]any{"body": body})
		}
	case StageEvent:
		if len(tc.Events) == 0 {
			return "event 环节的用例需要 events", nil
		}
		type outEvent struct {
			Event string `json:"event"`
			Data  string `json:"data"`
		}
		all := []outEvent{}
		for _, e := range tc.Events {
			data := []byte(e.Data)
			var s string
			if json.Unmarshal(e.Data, &s) == nil {
				data = []byte(s)
			}
			var evs []RouteEvent
			if evs, err = rs.Event(ctx, e.Event, data); err != nil {
				break
			}
			for _, o := range evs {
				all = append(all, outEvent{o.Name, string(o.Data)})
			}
		}
		out.Output, _ = json.Marshal(all)
	}
	return "", err
}
