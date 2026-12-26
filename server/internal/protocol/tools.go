package protocol

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/tidwall/gjson"
)

// Agent tool compatibility (docs/contracts/tool-compat.md).
//
// Responses clients such as Codex offer tools other protocols cannot express:
// namespaces, free-form custom tools and a client-side tool search. They are
// rewritten into plain functions before the regular converters run, and the
// calls the model makes are given their original shape back on the way out
// (tools_restore.go). Both sides work on Responses JSON, so one implementation
// serves Chat, Messages, plugin and native Responses upstreams alike.

// Tool policy values. "" always means automatic.
const (
	ToolAuto   = "auto"   // same as ""; lets a model override return to automatic
	ToolOff    = "off"    // no adaptation: strict keys reject, lenient keys drop
	ToolExpand = "expand" // namespaces, custom tools: also on native Responses
	ToolDrop   = "drop"   // web search, client metadata: always removed
	ToolReject = "reject" // web search: always refused
)

// ToolPolicy says how a channel handles agent tools.
type ToolPolicy struct {
	Mode           string `json:"mode,omitempty"`           // "" | off
	Namespaces     string `json:"namespaces,omitempty"`     // "" | expand | off
	CustomTools    string `json:"customTools,omitempty"`    // "" | expand | off
	WebSearch      string `json:"webSearch,omitempty"`      // "" | drop | reject
	ClientMetadata string `json:"clientMetadata,omitempty"` // "" | drop | off
}

// Validate returns the first field with an unknown value ("" = valid).
func (p ToolPolicy) Validate() string {
	for _, f := range []struct {
		name, value string
		allowed     []string
	}{
		{"mode", p.Mode, []string{ToolOff}},
		{"namespaces", p.Namespaces, []string{ToolExpand, ToolOff}},
		{"customTools", p.CustomTools, []string{ToolExpand, ToolOff}},
		{"webSearch", p.WebSearch, []string{ToolDrop, ToolReject}},
		{"clientMetadata", p.ClientMetadata, []string{ToolDrop, ToolOff}},
	} {
		if f.value != "" && f.value != ToolAuto && !slices.Contains(f.allowed, f.value) {
			return f.name
		}
	}
	return ""
}

// Explicit returns p with "auto" written as "".
func (p ToolPolicy) Explicit() ToolPolicy {
	for _, f := range []*string{&p.Mode, &p.Namespaces, &p.CustomTools, &p.WebSearch, &p.ClientMetadata} {
		if *f == ToolAuto {
			*f = ""
		}
	}
	return p
}

// Override returns p with o's non-empty fields.
func (p ToolPolicy) Override(o ToolPolicy) ToolPolicy {
	for _, f := range []struct{ dst, src *string }{
		{&p.Mode, &o.Mode}, {&p.Namespaces, &o.Namespaces}, {&p.CustomTools, &o.CustomTools},
		{&p.WebSearch, &o.WebSearch}, {&p.ClientMetadata, &o.ClientMetadata},
	} {
		if *f.src != "" {
			*f.dst = *f.src
		}
	}
	return p
}

// toolActions is a policy resolved for one conversion.
type toolActions struct {
	namespaces, custom, metadata, dropSearch, rejectSearch bool
	cross                                                  bool
}

func (p ToolPolicy) actions(client, upstream string) toolActions {
	if p.Mode == ToolOff {
		return toolActions{}
	}
	responses := client == OpenAIResponses
	cross := responses && upstream != OpenAIResponses
	auto := func(v string) bool { return v == "" || v == ToolAuto }
	return toolActions{
		cross:        cross,
		namespaces:   responses && p.Namespaces == ToolExpand || cross && auto(p.Namespaces),
		custom:       responses && p.CustomTools == ToolExpand || cross && auto(p.CustomTools),
		metadata:     responses && p.ClientMetadata == ToolDrop || cross && auto(p.ClientMetadata),
		dropSearch:   p.WebSearch == ToolDrop,
		rejectSearch: p.WebSearch == ToolReject,
	}
}

// needed is a cheap scan for anything the actions could touch, so ordinary
// requests keep their bytes and are not decoded a second time.
func (a toolActions) needed(body []byte) bool {
	has := func(s string) bool { return bytes.Contains(body, []byte(s)) }
	return a.namespaces && (has(`"namespace"`) || has(`"additional_tools"`) || has(`"tool_search`)) ||
		a.custom && has(`"custom`) ||
		a.metadata && has(`"client_metadata"`) ||
		a.cross && has(`"allowed_tools"`) ||
		(a.dropSearch || a.rejectSearch) && has(`web_search`)
}

// MayAdaptTools reports whether AdaptTools could change some request between
// the two dialects.
func MayAdaptTools(client, upstream string, p ToolPolicy) bool {
	return p.actions(client, upstream) != toolActions{}
}

// NeedsToolCompat reports whether AdaptTools may change this request.
func NeedsToolCompat(client, upstream string, body []byte, p ToolPolicy) bool {
	return p.actions(client, upstream).needed(body)
}

type toolKind byte

const (
	toolFunction toolKind = iota
	toolCustom
	toolSearch
)

// toolRef is a tool as the client knows it.
type toolRef struct {
	Namespace, Name string
	Kind            toolKind
}

func (r toolRef) plain() bool { return r.Kind == toolFunction && r.Namespace == "" }

// ToolMap relates the function names an upstream sees to the client's tools.
// It is a function of the request alone: Master and Edge derive the same one.
// A nil *ToolMap changes nothing.
type ToolMap struct {
	byFlat map[string]toolRef
	flat   map[toolRef]string
	// local finds the only tool with a local name, for models that call a
	// namespaced tool without its prefix. "" = ambiguous.
	local map[string]string
}

func newToolMap() *ToolMap {
	return &ToolMap{byFlat: map[string]toolRef{}, flat: map[toolRef]string{}, local: map[string]string{}}
}

const maxToolName = 64

func safeToolName(s string) string {
	return strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_' || r == '-' {
			return r
		}
		return '_'
	}, s)
}

// assign returns ref's upstream name, choosing one on first use. A name that
// is taken, too long or not allowed upstream gets a stable hash suffix.
func (m *ToolMap) assign(ref toolRef) string {
	if f, ok := m.flat[ref]; ok {
		return f
	}
	full := ref.Name
	if ref.Namespace != "" {
		full = ref.Namespace + "__" + ref.Name
	}
	name := safeToolName(full)
	_, taken := m.byFlat[name]
	if taken || name != full && !ref.plain() || len(name) > maxToolName {
		sum := sha256.Sum256([]byte(fmt.Sprintf("%d\x00%s\x00%s", ref.Kind, ref.Namespace, ref.Name)))
		suffix := "_" + hex.EncodeToString(sum[:4])
		name = name[:min(len(name), maxToolName-len(suffix))] + suffix
	}
	if ref.plain() {
		name = ref.Name // declared by the client: never renamed
	}
	m.flat[ref], m.byFlat[name] = name, ref
	if ref.Namespace != "" {
		if _, dup := m.local[ref.Name]; dup {
			m.local[ref.Name] = ""
		} else {
			m.local[ref.Name] = name
		}
	}
	return name
}

// history is assign for a call or a tool_choice, which may name a tool that
// is no longer declared, or declared as another kind.
func (m *ToolMap) history(ref toolRef) string {
	if _, ok := m.byFlat[ref.Name]; ok && ref.plain() {
		return ref.Name // already an upstream name
	}
	for _, k := range []toolKind{ref.Kind, toolFunction, toolCustom} {
		if f, ok := m.flat[toolRef{ref.Namespace, ref.Name, k}]; ok {
			return f
		}
	}
	return m.assign(ref)
}

// lookup finds the client's tool behind an upstream call.
func (m *ToolMap) lookup(name string) (toolRef, bool) {
	if ref, ok := m.byFlat[name]; ok {
		return ref, !ref.plain()
	}
	if f := m.local[name]; f != "" {
		return m.byFlat[f], true
	}
	return toolRef{}, false
}

func (m *ToolMap) mapped() bool {
	for _, ref := range m.byFlat {
		if !ref.plain() {
			return true
		}
	}
	return false
}

// agentTool is a Responses tool declaration.
type agentTool struct {
	Type        string            `json:"type"`
	Name        string            `json:"name"`
	Description string            `json:"description"`
	Parameters  json.RawMessage   `json:"parameters"`
	Strict      *bool             `json:"strict"`
	Execution   string            `json:"execution"`
	Tools       []json.RawMessage `json:"tools"`
	Format      *struct {
		Type       string `json:"type"`
		Syntax     string `json:"syntax"`
		Definition string `json:"definition"`
	} `json:"format"`
}

// codexPlainNamespace groups Codex's ordinary tools in its compact request
// form; it reads a call to one with no namespace at all.
const codexPlainNamespace = "functions"

func namespaceOf(s string) string {
	if s == codexPlainNamespace {
		return ""
	}
	return s
}

func isWebSearchType(t string) bool { return strings.HasPrefix(t, "web_search") }

// toolAdapter is the state of one AdaptTools call.
type toolAdapter struct {
	toolActions
	m     *ToolMap
	is    issues
	tools []json.RawMessage // rewritten declarations, in order
	seen  map[string]string // upstream name -> declaration
	notes map[string][]string
}

func (a *toolAdapter) note(kind, item string) {
	if !slices.Contains(a.notes[kind], item) {
		a.notes[kind] = append(a.notes[kind], item)
	}
}

// AdaptTools applies p to a client request. The result is a request of the
// same dialect; tools is nil when responses need no restoring. warnings name
// what was converted, removed or degraded.
func AdaptTools(client, upstream string, body []byte, p ToolPolicy, compat Compat) (out []byte, tools *ToolMap, warnings []string, err error) {
	act := p.actions(client, upstream)
	if !act.needed(body) {
		return body, nil, nil, nil
	}
	var top map[string]json.RawMessage
	if err := json.Unmarshal(body, &top); err != nil {
		return nil, nil, nil, invalid("请求体不是合法的 JSON：%v", err)
	}
	a := &toolAdapter{toolActions: act, m: newToolMap(), seen: map[string]string{}, notes: map[string][]string{}}
	var edits []memberEdit
	if a.metadata && !isNull(top["client_metadata"]) {
		a.is.drop("client_metadata")
	}
	if _, ok := top["client_metadata"]; ok && a.metadata {
		edits = append(edits, memberEdit{name: "client_metadata"})
	}
	if a.dropSearch || a.rejectSearch {
		e, err := a.search(client, top)
		if err != nil {
			return nil, nil, nil, err
		}
		edits = append(edits, e...)
	}
	if client == OpenAIResponses && (a.namespaces || a.custom || a.cross) {
		e, err := a.responses(top)
		if err != nil {
			return nil, nil, nil, err
		}
		edits = append(edits, e...)
	}
	// Later edits of a member replace earlier ones (search, then tools).
	last := map[string]int{}
	for i, e := range edits {
		last[e.name] = i
	}
	final := edits[:0:0]
	for i, e := range edits {
		if last[e.name] == i {
			final = append(final, e)
		}
	}
	for _, k := range []string{"tools.namespace", "tools.custom", "tools.tool_search", "tools.duplicate"} {
		items := a.notes[k]
		if len(items) == 0 {
			continue
		}
		if len(items) > 8 {
			items = append(slices.Clone(items[:8]), fmt.Sprintf("+%d", len(items)-8))
		}
		a.is.drop(k + "(" + strings.Join(items, " ") + ")")
	}
	warnings, err = a.is.resolve(compat, upstream)
	if err != nil {
		return nil, nil, nil, err
	}
	out = body
	if len(final) > 0 {
		if out, err = setMembers(body, final...); err != nil {
			return nil, nil, nil, err
		}
	}
	if a.m.mapped() {
		tools = a.m
	}
	return out, tools, warnings, nil
}

func rawJSON(v any) json.RawMessage {
	b, _ := json.Marshal(v)
	return b
}

// search removes (or refuses) hosted web search. top is updated so the next
// step sees the result.
func (a *toolAdapter) search(client string, top map[string]json.RawMessage) ([]memberEdit, error) {
	var found bool
	var edits []memberEdit
	set := func(name string, v json.RawMessage) {
		found = true
		if v == nil {
			delete(top, name)
		} else {
			top[name] = v
		}
		edits = append(edits, memberEdit{name, v})
	}
	removed := map[string]bool{}
	var list []json.RawMessage
	left := 0
	if !isNull(top["tools"]) && json.Unmarshal(top["tools"], &list) == nil {
		keep := make([]json.RawMessage, 0, len(list))
		for _, t := range list {
			if typ := gjson.GetBytes(t, "type").Str; isWebSearchType(typ) {
				removed[typ] = true
				if n := gjson.GetBytes(t, "name").Str; n != "" {
					removed[n] = true
				}
				continue
			}
			keep = append(keep, t)
		}
		left = len(keep)
		if len(keep) < len(list) {
			if len(keep) == 0 {
				set("tools", nil)
			} else {
				set("tools", rawJSON(keep))
			}
		}
	}
	if client == OpenAIChat && !isNull(top["web_search_options"]) {
		set("web_search_options", nil)
	}
	if !found {
		return nil, nil
	}
	if a.rejectSearch {
		return nil, &ConvertError{Class: ErrUnsupportedParameter, Message: "该渠道不支持联网搜索（渠道的工具兼容设置为拒绝 web_search）", Fields: []string{"tools[].type=web_search"}}
	}
	a.is.drop("tools.web_search(dropped:channel_policy)")
	if tc := top["tool_choice"]; !isNull(tc) {
		name, required := toolChoiceTarget(tc)
		typ := gjson.GetBytes(tc, "type").Str
		required = required || typ == "any"
		if isWebSearchType(typ) || removed[name] || left == 0 && required {
			set("tool_choice", nil)
		}
	}
	if client == OpenAIResponses && !isNull(top["include"]) {
		var include []string
		if json.Unmarshal(top["include"], &include) == nil {
			kept := slices.DeleteFunc(slices.Clone(include), func(s string) bool { return strings.HasPrefix(s, "web_search_call") })
			if len(kept) < len(include) {
				set("include", rawJSON(kept))
			}
		}
	}
	return edits, nil
}

// responses rewrites the tools, the calls in the history and tool_choice.
func (a *toolAdapter) responses(top map[string]json.RawMessage) ([]memberEdit, error) {
	var tools, items []json.RawMessage
	if !isNull(top["tools"]) {
		if err := json.Unmarshal(top["tools"], &tools); err != nil {
			return nil, invalid("tools 必须是数组")
		}
	}
	_ = json.Unmarshal(top["input"], &items) // a string input has no calls

	// Tools a Codex request carries inside its input, or that an earlier tool
	// search returned, are offered after the declared ones.
	type step struct {
		drop bool
		raw  json.RawMessage
	}
	steps := make([]step, len(items))
	changed, lifted := false, false
	all := slices.Clone(tools)
	if a.namespaces {
		for i, it := range items {
			typ := gjson.GetBytes(it, "type").Str
			if typ != "additional_tools" && typ != "tool_search_output" {
				continue
			}
			var x agentTool
			if err := json.Unmarshal(it, &x); err != nil {
				return nil, invalid("input[%d]：%v", i, err)
			}
			all = append(all, x.Tools...)
			if typ == "additional_tools" {
				steps[i].drop, changed, lifted = true, true, true
			}
		}
	}
	// Plain functions keep their names, so they claim them first.
	for _, raw := range all {
		t := gjson.ParseBytes(raw)
		switch t.Get("type").Str {
		case "function":
			a.m.assign(toolRef{Name: t.Get("name").Str})
		case "namespace":
			if a.namespaces && namespaceOf(t.Get("name").Str) == "" {
				t.Get("tools").ForEach(func(_, n gjson.Result) bool {
					if n.Get("type").Str == "function" {
						a.m.assign(toolRef{Name: n.Get("name").Str})
					}
					return true
				})
			}
		}
	}
	for i, raw := range all {
		if err := a.tool(raw, i >= len(tools)); err != nil {
			return nil, err
		}
	}

	for i, it := range items {
		if steps[i].drop {
			continue
		}
		out, err := a.item(it)
		if err != nil {
			return nil, invalid("input[%d]：%v", i, err)
		}
		if out != nil {
			steps[i].raw, changed = out, true
		} else {
			steps[i].raw = it
		}
	}
	var edits []memberEdit
	if changed {
		in := make([]json.RawMessage, 0, len(steps))
		for _, s := range steps {
			if !s.drop {
				in = append(in, s.raw)
			}
		}
		edits = append(edits, memberEdit{"input", rawJSON(in)})
	}
	if lifted {
		// The compact form also asks for a reasoning context nobody else knows.
		if r := top["reasoning"]; gjson.GetBytes(r, "context").Exists() {
			if v, err := setMembers(r, memberEdit{name: "context"}); err == nil {
				edits = append(edits, memberEdit{"reasoning", v})
			}
		}
	}
	choice, err := a.choice(top["tool_choice"])
	if err != nil {
		return nil, err
	}
	if choice != nil {
		edits = append(edits, memberEdit{"tool_choice", choice})
	}
	if !slices.EqualFunc(tools, a.tools, func(x, y json.RawMessage) bool { return bytes.Equal(x, y) }) {
		if len(a.tools) == 0 {
			edits = append(edits, memberEdit{name: "tools"})
		} else {
			edits = append(edits, memberEdit{"tools", rawJSON(a.tools)})
		}
	}
	return edits, nil
}

// offer adds a declaration unless the same tool was already offered.
func (a *toolAdapter) offer(name string, decl json.RawMessage, found bool) {
	if prev, ok := a.seen[name]; ok {
		if prev != string(decl) && !found {
			a.note("tools.duplicate", safeToolName(name))
		}
		return
	}
	a.seen[name] = string(decl)
	a.tools = append(a.tools, decl)
}

// tool rewrites one declaration. found marks tools taken from the input,
// which commonly repeat declared ones.
func (a *toolAdapter) tool(raw json.RawMessage, found bool) error {
	var t agentTool
	if err := json.Unmarshal(raw, &t); err != nil {
		return invalid("tools 格式错误：%v", err)
	}
	switch {
	case t.Type == "function":
		a.offer(t.Name, raw, found)
	case t.Type == "custom" && a.custom:
		name := a.m.assign(toolRef{Name: t.Name, Kind: toolCustom})
		a.offer(name, functionTool(name, customDescription(t), customParameters, nil), found)
		a.note("tools.custom", safeToolName(t.Name))
	case t.Type == "tool_search" && a.namespaces && t.Execution == "client":
		name := a.m.assign(toolRef{Name: "tool_search", Kind: toolSearch})
		params := t.Parameters
		if isNull(params) {
			params = json.RawMessage(`{"type":"object","properties":{"query":{"type":"string"},"limit":{"type":"number"}},"required":["query"]}`)
		}
		a.offer(name, functionTool(name, t.Description, params, nil), found)
		a.note("tools.tool_search", "function")
	case t.Type == "namespace" && a.namespaces:
		ns := namespaceOf(t.Name)
		first := true
		for _, inner := range t.Tools {
			var n agentTool
			if err := json.Unmarshal(inner, &n); err != nil {
				return invalid("tools 格式错误：%v", err)
			}
			desc := n.Description
			if d := strings.TrimSpace(t.Description); first && d != "" && ns != "" && len(d) <= 1024 {
				// The namespace's own description survives on its first tool.
				desc = strings.TrimSpace(desc + "\n\n[" + ns + "] " + d)
			}
			switch n.Type {
			case "function":
				name := a.m.assign(toolRef{Namespace: ns, Name: n.Name})
				a.offer(name, functionTool(name, desc, unsealed(n.Parameters), n.Strict), found)
			case "custom":
				name := a.m.assign(toolRef{Namespace: ns, Name: n.Name, Kind: toolCustom})
				n.Description = desc
				if a.custom {
					a.offer(name, functionTool(name, customDescription(n), customParameters, nil), found)
				} else {
					decl, err := setMembers(inner, memberEdit{"name", rawJSON(name)}, memberEdit{"description", rawJSON(desc)})
					if err != nil {
						return err
					}
					a.offer(name, decl, found)
				}
			default:
				a.is.unsupportedField("tools[].tools[].type=" + safeToolName(n.Type))
				continue
			}
			first = false
		}
		if ns != "" {
			a.note("tools.namespace", fmt.Sprintf("%.64s:%d", safeToolName(ns), len(t.Tools)))
		}
	default:
		a.tools = append(a.tools, raw)
	}
	return nil
}

func functionTool(name, description string, params json.RawMessage, strict *bool) json.RawMessage {
	if isNull(params) {
		params = json.RawMessage(`{"type":"object","properties":{}}`)
	}
	return rawJSON(struct {
		Type        string          `json:"type"`
		Name        string          `json:"name"`
		Description string          `json:"description,omitempty"`
		Parameters  json.RawMessage `json:"parameters"`
		Strict      *bool           `json:"strict,omitempty"`
	}{"function", name, description, params, strict})
}

// customParameters is the schema a free-form tool is offered with.
var customParameters = json.RawMessage(`{"type":"object","properties":{"input":{"type":"string","description":"The complete free-form input of the tool, exactly as it should be run."}},"required":["input"],"additionalProperties":false}`)

func customDescription(t agentTool) string {
	d := strings.TrimSpace(t.Description)
	if d != "" {
		d += "\n\n"
	}
	d += "Pass the complete free-form input of this tool in the `input` string. It is handed over exactly as written; do not wrap it in JSON."
	if f := t.Format; f != nil && f.Type == "grammar" && strings.TrimSpace(f.Definition) != "" {
		d += "\n\nThe input must follow this " + strings.TrimSpace(f.Syntax+" grammar") + ":\n" + strings.TrimSpace(f.Definition)
	}
	return d
}

// unsealed removes Codex's "encrypted": true marks from a schema. They ask
// OpenAI to seal an argument; nothing else can, and calls are returned as not
// sealed (tools_restore.go).
func unsealed(schema json.RawMessage) json.RawMessage {
	if !bytes.Contains(schema, []byte(`"encrypted"`)) {
		return schema
	}
	dec := json.NewDecoder(bytes.NewReader(schema))
	dec.UseNumber()
	var v any
	if dec.Decode(&v) != nil {
		return schema
	}
	var strip func(any)
	strip = func(v any) {
		switch x := v.(type) {
		case map[string]any:
			if _, ok := x["encrypted"].(bool); ok {
				delete(x, "encrypted")
			}
			for _, c := range x {
				strip(c)
			}
		case []any:
			for _, c := range x {
				strip(c)
			}
		}
	}
	strip(v)
	return rawJSON(v)
}

// item rewrites one input item, or returns nil to keep it. Rewritten items
// lose their id: it carries the prefix of the original item type.
func (a *toolAdapter) item(raw json.RawMessage) (json.RawMessage, error) {
	var it struct {
		Type      string            `json:"type"`
		CallID    string            `json:"call_id"`
		Name      string            `json:"name"`
		Namespace string            `json:"namespace"`
		Input     string            `json:"input"`
		Arguments json.RawMessage   `json:"arguments"`
		Output    json.RawMessage   `json:"output"`
		Execution string            `json:"execution"`
		Tools     []json.RawMessage `json:"tools"`
	}
	switch typ := gjson.GetBytes(raw, "type").Str; typ {
	case "function_call", "custom_tool_call", "custom_tool_call_output", "tool_search_call", "tool_search_output":
		if err := json.Unmarshal(raw, &it); err != nil {
			return nil, err
		}
	default:
		return nil, nil
	}
	ns := namespaceOf(it.Namespace)
	call := func(name, args string) json.RawMessage {
		return rawJSON(map[string]string{"type": "function_call", "call_id": it.CallID, "name": name, "arguments": args})
	}
	output := func(v json.RawMessage) json.RawMessage {
		if isNull(v) {
			v = json.RawMessage(`""`)
		}
		return rawJSON(map[string]any{"type": "function_call_output", "call_id": it.CallID, "output": v})
	}
	switch it.Type {
	case "function_call":
		if it.Namespace == "" || !a.namespaces {
			return nil, nil
		}
		name := a.m.history(toolRef{Namespace: ns, Name: it.Name})
		return setMembers(raw, memberEdit{name: "id"}, memberEdit{name: "namespace"}, memberEdit{name: "encrypted_function_args"}, memberEdit{"name", rawJSON(name)})
	case "custom_tool_call":
		if a.custom {
			name := a.m.history(toolRef{Namespace: ns, Name: it.Name, Kind: toolCustom})
			return call(name, string(rawJSON(map[string]string{"input": it.Input}))), nil
		}
		if it.Namespace != "" && a.namespaces {
			name := a.m.history(toolRef{Namespace: ns, Name: it.Name, Kind: toolCustom})
			return setMembers(raw, memberEdit{name: "namespace"}, memberEdit{"name", rawJSON(name)})
		}
	case "custom_tool_call_output":
		if a.custom {
			return output(it.Output), nil
		}
	case "tool_search_call":
		if a.namespaces && it.Execution != "server" {
			args := string(it.Arguments)
			var s string
			if json.Unmarshal(it.Arguments, &s) == nil {
				args = s
			}
			return call(a.m.history(toolRef{Name: "tool_search", Kind: toolSearch}), args), nil
		}
	case "tool_search_output":
		if a.namespaces && it.Execution != "server" {
			text := "No tools matched the search."
			if names := a.foundNames(it.Tools); len(names) > 0 {
				text = "These tools can be called now: " + strings.Join(names, ", ")
			}
			return output(rawJSON(text)), nil
		}
	}
	return nil, nil
}

// foundNames are the upstream names of the tools a search returned.
func (a *toolAdapter) foundNames(tools []json.RawMessage) []string {
	var names []string
	add := func(ns string, t gjson.Result) {
		ref := toolRef{Namespace: ns, Name: t.Get("name").Str}
		if t.Get("type").Str == "custom" {
			ref.Kind = toolCustom
		}
		if f, ok := a.m.flat[ref]; ok {
			names = append(names, f)
		}
	}
	for _, raw := range tools {
		t := gjson.ParseBytes(raw)
		if t.Get("type").Str != "namespace" {
			add("", t)
			continue
		}
		ns := namespaceOf(t.Get("name").Str)
		t.Get("tools").ForEach(func(_, n gjson.Result) bool {
			add(ns, n)
			return true
		})
	}
	return names
}

// choice converts tool_choice along with the tools; nil keeps it.
func (a *toolAdapter) choice(raw json.RawMessage) (json.RawMessage, error) {
	type target struct {
		Type      string            `json:"type"`
		Name      string            `json:"name"`
		Namespace string            `json:"namespace"`
		Mode      string            `json:"mode"`
		Tools     []json.RawMessage `json:"tools"`
	}
	var c target
	if isNull(raw) || json.Unmarshal(raw, &c) != nil {
		return nil, nil // a string such as "auto"
	}
	// names lists the upstream functions a target stands for.
	names := func(t target) (out []string, ok bool) {
		ns := namespaceOf(t.Namespace)
		switch {
		case t.Type == "function" && (t.Namespace == "" || a.namespaces):
			return []string{a.m.history(toolRef{Namespace: ns, Name: t.Name})}, true
		case t.Type == "custom" && a.custom:
			return []string{a.m.history(toolRef{Namespace: ns, Name: t.Name, Kind: toolCustom})}, true
		case t.Type == "tool_search" && a.namespaces:
			return []string{a.m.history(toolRef{Name: "tool_search", Kind: toolSearch})}, true
		case t.Type == "namespace" && a.namespaces:
			for ref, flat := range a.m.flat {
				if ref.Namespace == namespaceOf(t.Name) {
					out = append(out, flat)
				}
			}
			slices.Sort(out)
			return out, true
		}
		return nil, false
	}
	if c.Type != "allowed_tools" {
		n, ok := names(c)
		if !ok || len(n) != 1 || c.Type == "function" && c.Namespace == "" {
			return nil, nil
		}
		return rawJSON(map[string]string{"type": "function", "name": n[0]}), nil
	}
	allowed := map[string]bool{}
	entries := make([]json.RawMessage, 0, len(c.Tools))
	for _, e := range c.Tools {
		var t target
		if json.Unmarshal(e, &t) != nil {
			return nil, invalid("tool_choice.tools 格式错误")
		}
		n, ok := names(t)
		if !ok {
			allowed["type:"+t.Type] = true
			entries = append(entries, e)
			continue
		}
		for _, name := range n {
			allowed[name] = true
			entries = append(entries, rawJSON(map[string]string{"type": "function", "name": name}))
		}
	}
	if !a.cross {
		return setMembers(raw, memberEdit{"tools", rawJSON(entries)})
	}
	// Other protocols have no allow list: offer the allowed tools only.
	if c.Mode != "auto" && c.Mode != "required" {
		return nil, invalid("不支持的 tool_choice.mode %q", c.Mode)
	}
	a.tools = slices.DeleteFunc(a.tools, func(t json.RawMessage) bool {
		typ := gjson.GetBytes(t, "type").Str
		return !allowed[gjson.GetBytes(t, "name").Str] && (typ == "function" || !allowed["type:"+typ])
	})
	a.is.drop("tool_choice(allowed_tools->tools)")
	return rawJSON(c.Mode), nil
}
