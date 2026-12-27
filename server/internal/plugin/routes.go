package plugin

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"
)

// Routes a plugin registers on the gateway's own address
// (docs/contracts/plugin-routes.md, ADR-0012).

// BaseRaw is the pass-through base; the other bases are the dialogue
// protocols a channel can speak natively (named like protocol.OpenAIChat …).
const (
	BaseRaw       = "raw"
	BaseChat      = "openai.chat"
	BaseResponses = "openai.responses"
	BaseMessages  = "anthropic.messages"

	StreamNever  = "never"
	StreamAlways = "always"
	RetrySafe    = "safe"
	RetryAlways  = "always"

	maxRoutes       = 32
	maxRoutePath    = 200
	maxRouteParam   = 256
	maxRouteNames   = 32
	modelParam      = "model"
	modelPathPrefix = "path:"
	modelFixed      = "fixed:"
)

var nativeBases = []string{BaseChat, BaseResponses, BaseMessages}

// Route is one entry of the manifest's routes.
type Route struct {
	Base         string `json:"base"`
	Method       string `json:"method,omitempty"`
	Path         string `json:"path,omitempty"`
	UpstreamPath string `json:"upstreamPath,omitempty"`
	// Model locates the requested model: a JSON Pointer into the body,
	// "path:<param>" or "fixed:<name>".
	Model string `json:"model,omitempty"`
	// Stream is "never", "always" or the JSON Pointer of a boolean field.
	Stream string `json:"stream,omitempty"`
	// Text lists the body locations screened by request control. nil = not
	// declared, empty = declared to have no text.
	Text           *[]string   `json:"text,omitempty"`
	Usage          *RouteUsage `json:"usage,omitempty"`
	Task           *RouteTask  `json:"task,omitempty"`
	Query          []string    `json:"query,omitempty"`
	ForwardHeaders []string    `json:"forwardHeaders,omitempty"`
	Auth           string      `json:"auth,omitempty"`
	Retry          string      `json:"retry,omitempty"`
	// Handler runs JavaScript in the listed stages (routehandler.go).
	Handler *RouteHandler `json:"handler,omitempty"`
}

// RouteTask links the requests of an asynchronous upstream task.
type RouteTask struct {
	Kind   string `json:"kind"`
	Create string `json:"create,omitempty"` // JSON Pointer of the task id in the response
	Lookup string `json:"lookup,omitempty"` // path parameter holding the task id
}

// UsageKeys are the usage dimensions a route may report.
var UsageKeys = []string{"input", "inputTotal", "output", "cacheRead", "cacheWrite", "images", "audioSeconds", "characters"}

// RouteUsage is "perRequest" or the response locations of each dimension
// (several locations are summed).
type RouteUsage struct {
	PerRequest bool
	Fields     map[string][]string
}

func (u *RouteUsage) UnmarshalJSON(b []byte) error {
	var s string
	if json.Unmarshal(b, &s) == nil {
		if s != "perRequest" {
			return errors.New(`usage 只能是 "perRequest" 或对象`)
		}
		*u = RouteUsage{PerRequest: true}
		return nil
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(b, &raw); err != nil {
		return errors.New(`usage 只能是 "perRequest" 或对象`)
	}
	u.PerRequest, u.Fields = false, map[string][]string{}
	for k, v := range raw {
		var one string
		var many []string
		if json.Unmarshal(v, &one) == nil {
			many = []string{one}
		} else if json.Unmarshal(v, &many) != nil {
			return fmt.Errorf("usage.%s 只能是位置或位置列表", k)
		}
		u.Fields[k] = many
	}
	return nil
}

func (u RouteUsage) MarshalJSON() ([]byte, error) {
	if u.PerRequest {
		return []byte(`"perRequest"`), nil
	}
	out := make(map[string]any, len(u.Fields))
	for k, v := range u.Fields {
		if len(v) == 1 {
			out[k] = v[0]
		} else {
			out[k] = v
		}
	}
	return json.Marshal(out)
}

// NativeRoute is a dialogue protocol the channel's upstream speaks itself.
type NativeRoute struct {
	Dialect      string
	UpstreamPath string // "" = the dialect's default path
	Auth         string // "" = the channel type's default
}

// NativeRoutes returns the protocols the plugin declares. declared is false
// when the channel type alone decides (plugins from before routes existed).
func (m *Manifest) NativeRoutes() (routes []NativeRoute, declared bool) {
	if len(m.Routes) == 0 {
		if m.Extends == BaseResponses {
			return []NativeRoute{{Dialect: BaseResponses}}, true
		}
		return nil, false
	}
	for _, r := range m.Routes {
		if r.Base != BaseRaw {
			routes = append(routes, NativeRoute{Dialect: r.Base, UpstreamPath: r.UpstreamPath, Auth: r.Auth})
		}
	}
	return routes, true
}

// RawRoutes returns the pass-through routes in manifest order.
func (m *Manifest) RawRoutes() []Route {
	var out []Route
	for _, r := range m.Routes {
		if r.Base == BaseRaw {
			out = append(out, r)
		}
	}
	return out
}

// ---- path templates ----

type segment struct {
	param string // "" = literal
	text  string // the literal, or the fixed suffix after the parameter
}

// Template is a parsed route path. Each segment is literal text or one
// parameter with an optional literal suffix.
type Template struct {
	segs []segment
}

var (
	routeLiteralRe = regexp.MustCompile(`^[A-Za-z0-9._~:@-]+$`)
	routeParamRe   = regexp.MustCompile(`^\{([a-zA-Z][a-zA-Z0-9_]{0,40})\}([A-Za-z0-9._~:@-]*)$`)
	routeQueryRe   = regexp.MustCompile(`^[A-Za-z0-9_.\[\]$-]{1,64}$`)
	routeHeaderRe  = regexp.MustCompile("^[A-Za-z0-9!#$%&'*+.^_`|~-]{1,64}$")
	taskKindRe     = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,31}$`)
)

// ParseTemplate parses a path template.
func ParseTemplate(path string) (*Template, error) {
	if !strings.HasPrefix(path, "/") || len(path) > maxRoutePath {
		return nil, fmt.Errorf("必须以 / 开头，且不超过 %d 个字符", maxRoutePath)
	}
	t := &Template{}
	seen := map[string]bool{}
	for _, s := range strings.Split(path[1:], "/") {
		if m := routeParamRe.FindStringSubmatch(s); m != nil {
			if seen[m[1]] {
				return nil, fmt.Errorf("参数 {%s} 重复", m[1])
			}
			seen[m[1]] = true
			t.segs = append(t.segs, segment{param: m[1], text: m[2]})
			continue
		}
		if !routeLiteralRe.MatchString(s) || s == "." || s == ".." {
			return nil, fmt.Errorf("段 %q 无效（固定文本，或 {参数} 加可选的固定后缀）", s)
		}
		t.segs = append(t.segs, segment{text: s})
	}
	return t, nil
}

func (t *Template) index(param string) int {
	return slices.IndexFunc(t.segs, func(s segment) bool { return s.param != "" && s.param == param })
}

// Len is the number of path segments.
func (t *Template) Len() int { return len(t.segs) }

// Shape is the template without parameter names: templates of equal shape
// match the same paths.
func (t *Template) Shape() string {
	var b strings.Builder
	for _, s := range t.segs {
		b.WriteByte('/')
		if s.param != "" {
			b.WriteString("{}")
		}
		b.WriteString(s.text)
	}
	return b.String()
}

// SplitPath splits an escaped request path into decoded segments; ok is false
// for paths no template can match.
func SplitPath(escaped string) (segs []string, ok bool) {
	if len(escaped) < 2 || escaped[0] != '/' {
		return nil, false
	}
	segs = strings.Split(escaped[1:], "/")
	for i, s := range segs {
		if strings.IndexByte(s, '%') < 0 {
			continue
		}
		d, err := url.PathUnescape(s)
		if err != nil {
			return nil, false
		}
		segs[i] = d
	}
	return segs, true
}

// Match matches decoded path segments and returns the parameters.
func (t *Template) Match(segs []string) (map[string]string, bool) {
	if len(segs) != len(t.segs) {
		return nil, false
	}
	for i, s := range t.segs {
		if s.param == "" {
			if segs[i] != s.text {
				return nil, false
			}
		} else if v, ok := strings.CutSuffix(segs[i], s.text); !ok || !validParam(v) {
			return nil, false
		}
	}
	params := map[string]string{}
	for i, s := range t.segs {
		if s.param != "" {
			params[s.param] = strings.TrimSuffix(segs[i], s.text)
		}
	}
	return params, true
}

func validParam(v string) bool {
	return v != "" && len(v) <= maxRouteParam && v != "." && v != ".." &&
		!strings.ContainsFunc(v, func(r rune) bool {
			return r == '/' || r == '\\' || r == unicode.ReplacementChar || unicode.IsControl(r)
		})
}

// Expand builds an escaped path from the template.
func (t *Template) Expand(params map[string]string) (string, error) {
	var b strings.Builder
	for _, s := range t.segs {
		b.WriteByte('/')
		if s.param == "" {
			b.WriteString(s.text)
			continue
		}
		v := params[s.param]
		if v == "" || ((v == "." || v == "..") && s.text == "") {
			return "", fmt.Errorf("path parameter %q is invalid", s.param)
		}
		b.WriteString(url.PathEscape(v))
		b.WriteString(s.text)
	}
	return b.String(), nil
}

// Overlaps reports whether some path matches both templates.
func (t *Template) Overlaps(o *Template) bool {
	if len(t.segs) != len(o.segs) {
		return false
	}
	for i, a := range t.segs {
		b := o.segs[i]
		if a.param == "" && b.param != "" {
			a, b = b, a
		}
		switch {
		case a.param == "": // both literal
			if a.text != b.text {
				return false
			}
		case b.param == "": // parameter against literal
			if len(b.text) <= len(a.text) || !strings.HasSuffix(b.text, a.text) {
				return false
			}
		default:
			if !strings.HasSuffix(a.text, b.text) && !strings.HasSuffix(b.text, a.text) {
				return false
			}
		}
	}
	return true
}

// compareSegment orders by specificity: literal > longer suffix > shorter.
func compareSegment(a, b segment) int {
	switch {
	case a.param == "" && b.param == "":
		return 0
	case a.param == "":
		return 1
	case b.param == "":
		return -1
	}
	return len(a.text) - len(b.text)
}

// Compare orders templates by specificity from the left (positive = t is
// tried first).
func (t *Template) Compare(o *Template) int {
	for i := range min(len(t.segs), len(o.segs)) {
		if c := compareSegment(t.segs[i], o.segs[i]); c != 0 {
			return c
		}
	}
	return 0
}

// Ambiguous reports whether both templates match a common path although
// neither is at least as specific in every segment.
func (t *Template) Ambiguous(o *Template) bool {
	if !t.Overlaps(o) {
		return false
	}
	more, less := false, false
	for i := range t.segs {
		c := compareSegment(t.segs[i], o.segs[i])
		more, less = more || c > 0, less || c < 0
	}
	return more && less
}

// ---- reserved addresses ----

// reservedRoots are first path segments owned by the server and the web app.
// Tests compare them with the registered core and front-end routes.
var reservedRoots = []string{
	"api", "console", "login", "models", "join", "benefits", "events", "dashboard", "healthz", "readyz", "metrics", "assets", ".well-known", "internal",
	// Top-level addresses the console keeps for old bookmarks.
	"notifications", "settings", "channels", "plugins", "plaza", "my-models", "keys", "model-routes", "logs", "stats", "billing", "membership", "store", "referral", "admin", "routes", "groups",
}

// reservedPaths are the core data-plane endpoints (any method).
var reservedPaths = mustTemplates(
	"/v1/models", "/v1/chat/completions", "/v1/completions", "/v1/responses", "/v1/embeddings", "/v1/rerank",
	"/v1/images/generations", "/v1/images/edits", "/v1/images/variations",
	"/v1/audio/transcriptions", "/v1/audio/translations", "/v1/audio/speech",
	"/v1/messages", "/v1/messages/count_tokens", "/v1/account", "/v1/workspaces/account",
	"/v1/dashboard/billing/subscription", "/v1/dashboard/billing/usage",
)

func mustTemplates(paths ...string) []*Template {
	out := make([]*Template, len(paths))
	for i, p := range paths {
		t, err := ParseTemplate(p)
		if err != nil {
			panic(p + ": " + err.Error())
		}
		out[i] = t
	}
	return out
}

// ReservedPath explains why a route may not use the template ("" = allowed).
func ReservedPath(t *Template) string {
	if t.Len() < 2 {
		return "至少需要两段"
	}
	if t.segs[0].param != "" {
		return "第一段必须是固定文本"
	}
	if slices.Contains(reservedRoots, strings.ToLower(t.segs[0].text)) {
		return "/" + t.segs[0].text + " 由平台保留"
	}
	for _, r := range reservedPaths {
		if t.Overlaps(r) {
			return "与平台内置地址 " + r.Shape() + " 重叠"
		}
	}
	return ""
}

// ---- compiled raw routes ----

// RawRoute is a validated raw route ready for matching.
type RawRoute struct {
	Route
	Client   *Template
	Upstream *Template
}

// CompileRaw parses the templates of a raw route.
func CompileRaw(r Route) (*RawRoute, error) {
	c, err := ParseTemplate(r.Path)
	if err != nil {
		return nil, err
	}
	u, err := ParseTemplate(r.UpstreamPath)
	if err != nil {
		return nil, err
	}
	return &RawRoute{Route: r, Client: c, Upstream: u}, nil
}

// Key identifies the address: routes with equal keys share it.
func (r *RawRoute) Key() string { return r.Method + " " + r.Client.Shape() }

// Ingress describes what the gateway reads before a channel is chosen. All
// routes sharing an address must agree on it.
func (r *RawRoute) Ingress() string {
	pos := func(name string) string { return "#" + strconv.Itoa(r.Client.index(name)) }
	model := r.Model
	if p, ok := strings.CutPrefix(model, modelPathPrefix); ok {
		model = modelPathPrefix + pos(p)
	}
	out := []string{model, r.Stream}
	if t := r.Task; t != nil {
		lookup := ""
		if t.Lookup != "" {
			lookup = pos(t.Lookup)
		}
		out = append(out, t.Kind, t.Create, lookup)
	}
	b, _ := json.Marshal(out)
	return string(b)
}

// ModelParam is the path parameter holding the model ("" = none).
func (r *RawRoute) ModelParam() string {
	p, _ := strings.CutPrefix(r.Model, modelPathPrefix)
	if p == r.Model {
		return ""
	}
	return p
}

// FixedModel is the constant model name ("" = none).
func (r *RawRoute) FixedModel() string {
	p, ok := strings.CutPrefix(r.Model, modelFixed)
	if !ok {
		return ""
	}
	return p
}

// ModelPointer is the body location of the model ("" = none).
func (r *RawRoute) ModelPointer() string {
	if strings.HasPrefix(r.Model, "/") {
		return r.Model
	}
	return ""
}

// ---- validation ----

func validPointer(p string) bool {
	if !strings.HasPrefix(p, "/") || len(p) < 2 || len(p) > 256 {
		return false
	}
	for i := 0; i < len(p); i++ {
		if p[i] == '~' && (i+1 == len(p) || p[i+1] != '0' && p[i+1] != '1') {
			return false
		}
	}
	return true
}

// unforwardable headers never cross the gateway: credentials, routing and
// framing (docs/contracts/plugin-routes.md §8).
var unforwardable = []string{
	"cookie", "authorization", "proxy-authorization", "proxy-authenticate", "x-api-key", "host", "forwarded", "via", "x-real-ip", "true-client-ip",
	"connection", "keep-alive", "proxy-connection", "te", "trailer", "transfer-encoding", "upgrade",
	"content-length", "content-type", "content-encoding", "accept-encoding", "expect", "origin", "referer",
}

// ForwardableHeader reports whether a client header may be sent upstream.
func ForwardableHeader(name string) bool {
	n := strings.ToLower(name)
	return routeHeaderRe.MatchString(name) && !slices.Contains(unforwardable, n) &&
		!strings.HasPrefix(n, "x-forwarded-") && !strings.HasPrefix(n, "cf-") && !strings.HasPrefix(n, "x-omnigate-")
}

// AuthHeader returns the header of a route's auth value ("" = invalid).
func AuthHeader(auth string) string {
	switch auth {
	case "bearer":
		return "Authorization"
	case "x-api-key":
		return "X-Api-Key"
	}
	if h, ok := strings.CutPrefix(auth, "header:"); ok && ForwardableHeader(h) {
		return h
	}
	return ""
}

// validateRoutes checks the routes section.
func (m *Manifest) validateRoutes() []Diagnostic {
	if m.Routes == nil {
		return nil
	}
	var ds []Diagnostic
	if m.Protocol == ProtocolCustom || !m.HasKind(KindChannel) {
		return []Diagnostic{merr("routes 只用于使用 extends 的渠道插件")}
	}
	if len(m.Routes) == 0 {
		return []Diagnostic{merr("routes 不能是空列表（没有路由时请省略）")}
	}
	if len(m.Routes) > maxRoutes {
		return []Diagnostic{merr("routes 最多 %d 条", maxRoutes)}
	}
	native := map[string]bool{}
	var raws []*RawRoute
	for i, r := range m.Routes {
		add := func(format string, a ...any) {
			ds = append(ds, merr("routes[%d]："+format, append([]any{i}, a...)...))
		}
		if r.Base == BaseRaw {
			if c := validateRaw(r, add); c != nil {
				for _, o := range raws {
					switch {
					case o.Method != c.Method:
					case o.Client.Shape() == c.Client.Shape():
						add("%s %s 重复声明", r.Method, r.Path)
					case o.Client.Ambiguous(c.Client):
						add("%s 与 %s 无法分出匹配先后", r.Path, o.Path)
					}
				}
				raws = append(raws, c)
			}
			continue
		}
		if !slices.Contains(nativeBases, r.Base) {
			add("base %q 无效（%s 或 raw）", r.Base, strings.Join(nativeBases, "、"))
			continue
		}
		if native[r.Base] {
			add("%s 重复声明", r.Base)
		}
		native[r.Base] = true
		if r.Method != "" || r.Path != "" || r.Model != "" || r.Stream != "" || r.Text != nil || r.Usage != nil || r.Task != nil ||
			r.Query != nil || r.ForwardHeaders != nil || r.Retry != "" || r.Handler != nil {
			add("%s 只能设置 upstreamPath 和 auth", r.Base)
		}
		if r.Base != m.Extends && (r.UpstreamPath == "" || r.Auth == "") {
			add("%s 与 extends 不同，必须设置 upstreamPath 和 auth", r.Base)
		}
		if r.UpstreamPath != "" {
			if t, err := ParseTemplate(r.UpstreamPath); err != nil {
				add("upstreamPath %v", err)
			} else if slices.ContainsFunc(t.segs, func(s segment) bool { return s.param != "" }) {
				add("%s 的 upstreamPath 不能包含参数", r.Base)
			}
		}
		if r.Auth != "" && AuthHeader(r.Auth) == "" {
			add("auth 只能是 bearer、x-api-key 或 header:<名称>")
		}
	}
	creates, lookups := map[string]bool{}, map[string]bool{}
	for _, r := range raws {
		if r.Task != nil {
			creates[r.Task.Kind] = creates[r.Task.Kind] || r.Task.Create != ""
			lookups[r.Task.Kind] = lookups[r.Task.Kind] || r.Task.Lookup != ""
		}
	}
	for _, k := range sortedKeys(creates) {
		if creates[k] != lookups[k] {
			ds = append(ds, merr("routes：任务类型 %q 的 create 和 lookup 必须成对出现", k))
		}
	}
	if len(raws) > 0 && len(m.Hooks) > 0 {
		d := merr("raw 路由不执行 hooks（%s 对它们无效）", strings.Join(m.Hooks, "、"))
		d.Severity = "warning"
		ds = append(ds, d)
	}
	return ds
}

// validateRaw checks one raw route; nil when its paths cannot be parsed.
func validateRaw(r Route, add func(string, ...any)) *RawRoute {
	if r.Method != http.MethodGet && r.Method != http.MethodPost && r.Method != http.MethodDelete {
		add("method 只能是 GET、POST 或 DELETE")
	}
	post := r.Method == http.MethodPost
	c, err := ParseTemplate(r.Path)
	if err != nil {
		add("path %v", err)
		return nil
	}
	if msg := ReservedPath(c); msg != "" {
		add("path %s 不可用：%s", r.Path, msg)
	}
	u, err := ParseTemplate(r.UpstreamPath)
	if err != nil {
		add("upstreamPath %v", err)
		return nil
	}
	out := &RawRoute{Route: r, Client: c, Upstream: u}

	lookup := r.Task != nil && r.Task.Lookup != ""
	switch {
	case r.Model == "" && !lookup:
		add("必须设置 model 或 task.lookup")
	case r.Model != "" && lookup:
		add("model 与 task.lookup 不能同时设置")
	case r.Model == "":
	case out.ModelParam() != "":
		if c.index(out.ModelParam()) < 0 {
			add("model 引用的参数 {%s} 不在 path 中", out.ModelParam())
		}
		if u.index(modelParam) < 0 {
			add("model 取自 path 时，upstreamPath 必须用 {model} 写入上游模型名")
		}
	case out.FixedModel() != "":
		if len(out.FixedModel()) > 128 {
			add("fixed: 的模型名过长")
		}
	case !validPointer(r.Model):
		add("model 只能是 JSON Pointer、path:<参数> 或 fixed:<模型名>")
	case !post:
		add("只有 POST 可以从请求体读取 model")
	}
	if c.index(modelParam) >= 0 && r.Model != modelPathPrefix+modelParam {
		add("path 中的 {model} 只能用作模型名（model: \"path:model\"）")
	}
	for _, s := range u.segs {
		switch {
		case s.param == "":
		case s.param == modelParam:
			if r.Model == "" {
				add("没有 model 的路由不能在 upstreamPath 中使用 {model}")
			}
		case s.param == out.ModelParam():
			add("upstreamPath 应使用 {model}，而不是客户端的模型参数 {%s}", s.param)
		case c.index(s.param) < 0:
			add("upstreamPath 中的 {%s} 不在 path 中", s.param)
		}
	}

	if post && (r.Stream == "" || r.Text == nil) {
		add("POST 必须设置 stream 和 text（没有文本时写 []）")
	}
	if !post && (r.Text != nil || strings.HasPrefix(r.Stream, "/")) {
		add("%s 没有请求体，不能设置 text 或从请求体读取 stream", r.Method)
	}
	if r.Stream != "" && r.Stream != StreamNever && r.Stream != StreamAlways && !validPointer(r.Stream) {
		add("stream 只能是 never、always 或 JSON Pointer")
	}
	if r.Text != nil {
		if len(*r.Text) > maxRouteNames {
			add("text 最多 %d 个位置", maxRouteNames)
		}
		for _, p := range *r.Text {
			if !validPointer(p) {
				add("text 中的 %q 不是 JSON Pointer", p)
			}
		}
	}

	switch {
	case r.Usage == nil && r.Model != "":
		add("使用 model 的路由必须设置 usage")
	case r.Usage != nil && lookup:
		add("task.lookup 不计费，不能设置 usage")
	case r.Usage != nil && !r.Usage.PerRequest:
		if len(r.Usage.Fields) == 0 {
			add("usage 至少声明一项用量")
		}
		for _, k := range sortedKeys(r.Usage.Fields) {
			ps := r.Usage.Fields[k]
			if !slices.Contains(UsageKeys, k) {
				add("usage.%s 不受支持", k)
			}
			if len(ps) == 0 || len(ps) > 8 || slices.ContainsFunc(ps, func(p string) bool { return !validPointer(p) }) {
				add("usage.%s 必须是 1–8 个 JSON Pointer", k)
			}
		}
		if r.Usage.Fields["input"] != nil && r.Usage.Fields["inputTotal"] != nil {
			add("usage.input 与 usage.inputTotal 只能二选一")
		}
	}

	if t := r.Task; t != nil {
		if !taskKindRe.MatchString(t.Kind) {
			add("task.kind 无效（小写字母开头，最长 32 个字符）")
		}
		switch {
		case (t.Create == "") == (t.Lookup == ""):
			add("task 必须设置 create 或 lookup 其中之一")
		case t.Create != "" && !validPointer(t.Create):
			add("task.create 必须是 JSON Pointer")
		case t.Create != "" && (!post || r.Stream != StreamNever):
			add("task.create 只能用于 stream: \"never\" 的 POST")
		case t.Lookup != "" && c.index(t.Lookup) < 0:
			add("task.lookup 引用的参数 {%s} 不在 path 中", t.Lookup)
		}
	}
	if len(r.Query) > maxRouteNames || slices.ContainsFunc(r.Query, func(q string) bool { return !routeQueryRe.MatchString(q) }) {
		add("query 最多 %d 个合法的参数名", maxRouteNames)
	}
	if len(r.ForwardHeaders) > maxRouteNames {
		add("forwardHeaders 最多 %d 个", maxRouteNames)
	}
	for _, h := range r.ForwardHeaders {
		if !ForwardableHeader(h) || strings.EqualFold(h, AuthHeader(r.Auth)) {
			add("forwardHeaders 不能包含 %q", h)
		}
	}
	switch {
	case r.Auth == AuthNone:
		if !r.Handles(StageRequest) {
			add("auth: \"none\" 必须由处理函数的 request 提供鉴权")
		}
	case r.Auth != "" && AuthHeader(r.Auth) == "":
		add("auth 只能是 bearer、x-api-key、header:<名称> 或 none")
	}
	if r.Handler != nil {
		r.Handler.validate(r, add)
	}
	if r.Retry != "" && r.Retry != RetrySafe && r.Retry != RetryAlways {
		add("retry 只能是 safe 或 always")
	}
	return out
}

// ---- approval diff ----

const routeDiffPrefix = "route:"

// routeItem is the display form of a route in the permission diff.
func (r Route) item() string {
	if r.Base == BaseRaw {
		s := routeDiffPrefix + r.Method + " " + r.Path + " → " + r.UpstreamPath
		if r.Handler != nil {
			s += " (" + r.Handler.Name + ": " + strings.Join(r.Handler.On, ", ") + ")"
		}
		return s
	}
	s := routeDiffPrefix + r.Base
	if r.UpstreamPath != "" {
		s += " → " + r.UpstreamPath
	}
	if r.Auth != "" {
		s += " (" + r.Auth + ")"
	}
	return s
}

// DiffManifests is DiffPermissions including routes: a new route and any
// change of a raw route's declaration count as added; removed routes are
// listed but need no approval.
func DiffManifests(prev *Manifest, next *Manifest) PermissionDiff {
	var d PermissionDiff
	before := map[string]bool{}
	fp := func(r Route) string { b, _ := json.Marshal(r); return string(b) }
	if prev == nil {
		d = DiffPermissions(nil, next.Permissions)
	} else {
		d = DiffPermissions(&prev.Permissions, next.Permissions)
		for _, r := range prev.Routes {
			before[fp(r)] = true
		}
	}
	after := map[string]bool{}
	for _, r := range next.Routes {
		after[r.item()] = true
		if !before[fp(r)] {
			d.Added = append(d.Added, r.item())
		}
	}
	if prev != nil {
		for _, r := range prev.Routes {
			if !after[r.item()] {
				d.Removed = append(d.Removed, r.item())
			}
		}
	}
	return d
}

// NeedsApproval reports whether the change must be reviewed. Dropping a route
// only reduces what the plugin serves.
func (d PermissionDiff) NeedsApproval() bool {
	return len(d.Added) > 0 || slices.ContainsFunc(d.Removed, func(s string) bool { return !strings.HasPrefix(s, routeDiffPrefix) })
}

// Conflict explains why two raw routes cannot be served together ("" = fine).
func Conflict(a, b *RawRoute) string {
	switch {
	case a.Method != b.Method:
		return ""
	case a.Client.Shape() == b.Client.Shape():
		if a.Ingress() != b.Ingress() {
			return "同一地址的 model、stream 或 task 声明不一致"
		}
		return ""
	case a.Client.Ambiguous(b.Client):
		return "两个地址模板无法分出匹配先后"
	}
	return ""
}
