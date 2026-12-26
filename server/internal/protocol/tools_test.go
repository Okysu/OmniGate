package protocol

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"testing"

	"github.com/tidwall/gjson"
)

// codexRequest has everything Codex sends that Chat Completions cannot
// express, including a history of earlier calls.
const codexRequest = `{"model":"m","stream":true,"client_metadata":{"x-codex-installation-id":"secret"},
"tools":[
 {"type":"function","name":"shell","parameters":{"type":"object","properties":{}}},
 {"type":"namespace","name":"collaboration","description":"Work with agents.","tools":[
  {"type":"function","name":"spawn_agent","description":"Start one.","parameters":{"type":"object","properties":{"message":{"type":"string","encrypted":true},"encrypted":{"type":"boolean"}}}},
  {"type":"custom","name":"note","description":"Write a note."}]},
 {"type":"custom","name":"apply_patch","description":"Edit files.","format":{"type":"grammar","syntax":"lark","definition":"start: patch"}},
 {"type":"tool_search","execution":"client","description":"Find tools."}],
"tool_choice":{"type":"function","namespace":"collaboration","name":"spawn_agent"},
"input":[
 {"type":"message","role":"user","content":"hi"},
 {"type":"function_call","id":"fc_1","call_id":"c1","namespace":"collaboration","name":"spawn_agent","arguments":"{\"message\":\"go\"}","encrypted_function_args":[]},
 {"type":"function_call_output","call_id":"c1","output":"ok"},
 {"type":"custom_tool_call","id":"ctc_1","call_id":"c2","name":"apply_patch","input":"*** Begin \"Patch\"\n"},
 {"type":"custom_tool_call_output","call_id":"c2","output":"done"},
 {"type":"tool_search_call","call_id":"c3","execution":"client","arguments":{"query":"mail"}},
 {"type":"tool_search_output","call_id":"c3","execution":"client","tools":[{"type":"namespace","name":"mail","tools":[{"type":"function","name":"send","parameters":{"type":"object"}}]}]},
 {"type":"function_call","call_id":"c4","namespace":"gone","name":"old","arguments":"{}"},
 {"type":"function_call_output","call_id":"c4","output":"ok"}]}`

func adapt(t *testing.T, client, upstream, body string, p ToolPolicy, compat Compat) (gjson.Result, *ToolMap, string) {
	t.Helper()
	out, m, w, err := AdaptTools(client, upstream, []byte(body), p, compat)
	if err != nil {
		t.Fatal(err)
	}
	if !json.Valid(out) {
		t.Fatalf("invalid JSON: %s", out)
	}
	return gjson.ParseBytes(out), m, strings.Join(w, ",")
}

func TestAdaptCodexRequest(t *testing.T) {
	// Every conversion is lossless, so strict keys work too.
	out, m, warnings := adapt(t, OpenAIResponses, OpenAIChat, codexRequest, ToolPolicy{}, Strict)
	if m == nil || strings.Contains(out.Raw, "secret") {
		t.Fatalf("map = %v, body = %s", m, out.Raw)
	}
	names := out.Get("tools.#.name").Raw
	if names != `["shell","collaboration__spawn_agent","collaboration__note","apply_patch","tool_search","mail__send"]` {
		t.Fatalf("tools = %s", names)
	}
	if n := len(out.Get(`tools.#(type!="function")#`).Array()); n != 0 {
		t.Fatalf("%d tools are not functions", n)
	}
	spawn := out.Get("tools.1")
	if spawn.Get("parameters.properties.message.encrypted").Exists() || !spawn.Get("parameters.properties.encrypted.type").Exists() ||
		!strings.Contains(spawn.Get("description").Str, "Work with agents.") {
		t.Fatalf("spawn_agent = %s", spawn.Raw)
	}
	if d := out.Get("tools.3.description").Str; !strings.Contains(d, "Edit files.") || !strings.Contains(d, "start: patch") {
		t.Fatalf("apply_patch description = %s", d)
	}
	if out.Get("tool_choice.name").Str != "collaboration__spawn_agent" || out.Get("tool_choice.namespace").Exists() {
		t.Fatalf("tool_choice = %s", out.Get("tool_choice").Raw)
	}
	if got := out.Get("input.#.name").Raw; got != `["collaboration__spawn_agent","apply_patch","tool_search","gone__old"]` {
		t.Fatalf("history = %s", got)
	}
	if got := gjson.Get(out.Get("input.3.arguments").Str, "input").Str; got != "*** Begin \"Patch\"\n" {
		t.Fatalf("custom input = %q", got)
	}
	if got := out.Get("input.6.output").Str; !strings.Contains(got, "mail__send") {
		t.Fatalf("search output = %q", got)
	}
	for _, w := range []string{"client_metadata", "tools.namespace(collaboration:2 mail:1)", "tools.custom(apply_patch)", "tools.tool_search(function)"} {
		if !strings.Contains(warnings, w) {
			t.Errorf("warnings %q lack %q", warnings, w)
		}
	}
	// The result converts to every other protocol in strict mode.
	for _, up := range []string{OpenAIChat, Anthropic} {
		if _, _, err := ConvertRequest(OpenAIResponses, up, []byte(out.Raw), "up", "", Strict); err != nil {
			t.Errorf("%s: %v", up, err)
		}
	}
}

func TestAdaptKeepsBytes(t *testing.T) {
	// A native Responses upstream, and requests without agent tools.
	for _, c := range []struct{ up, body string }{
		{OpenAIResponses, codexRequest},
		{OpenAIChat, `{"model":"m", "input":"namespace and web_search", "tools":[{"type":"function","name":"f"}]}`},
	} {
		out, m, w, err := AdaptTools(OpenAIResponses, c.up, []byte(c.body), ToolPolicy{}, Strict)
		if err != nil || m != nil || w != nil || string(out) != c.body {
			t.Fatalf("%s: %v %v %v %s", c.up, err, m, w, out)
		}
	}
	// Asking for expansion on a native upstream converts there as well.
	out, m, _ := adapt(t, OpenAIResponses, OpenAIResponses, codexRequest, ToolPolicy{Namespaces: ToolExpand, CustomTools: ToolExpand, ClientMetadata: ToolDrop}, Strict)
	if m == nil || strings.Contains(out.Raw, `"namespace"`) || out.Get("client_metadata").Exists() || out.Get("tools.3.type").Str != "function" {
		t.Fatalf("expanded = %s", out.Raw)
	}
	// Namespaces only: custom tools stay custom under their flat name.
	out, _, _ = adapt(t, OpenAIResponses, OpenAIResponses, codexRequest, ToolPolicy{Namespaces: ToolExpand}, Strict)
	if out.Get("tools.2.type").Str != "custom" || out.Get("tools.2.name").Str != "collaboration__note" || !out.Get("client_metadata").Exists() {
		t.Fatalf("namespaces only = %s", out.Raw)
	}
	// Turned off, the regular strict / lenient rules decide.
	if _, _, err := ConvertRequest(OpenAIResponses, OpenAIChat, []byte(codexRequest), "m", "", Strict); err == nil {
		t.Fatal("strict accepted raw agent tools")
	}
	if _, m, w, _ := AdaptTools(OpenAIResponses, OpenAIChat, []byte(codexRequest), ToolPolicy{Mode: ToolOff}, Strict); m != nil || w != nil {
		t.Fatal("mode off still converts")
	}
}

func TestToolNames(t *testing.T) {
	long := strings.Repeat("n", 60)
	body := fmt.Sprintf(`{"model":"m","input":"x","tools":[
 {"type":"namespace","name":"a","tools":[{"type":"function","name":"b"},{"type":"function","name":"b"},{"type":"function","name":"b","description":"other"},{"type":"function","name":%q},{"type":"function","name":"点"}]},
 {"type":"namespace","name":"a__b","tools":[{"type":"function","name":"c"}]},
 {"type":"namespace","name":"a","tools":[{"type":"function","name":"b__c"}]},
 {"type":"custom","name":"shell"},
 {"type":"function","name":"a__b"},{"type":"function","name":"shell"}]}`, long)
	out, m, w := adapt(t, OpenAIResponses, OpenAIChat, body, ToolPolicy{}, Strict)
	seen := map[string]bool{}
	for _, n := range out.Get("tools.#.name").Array() {
		if seen[n.Str] || len(n.Str) > 64 || safeToolName(n.Str) != n.Str {
			t.Errorf("bad name %q", n.Str)
		}
		seen[n.Str] = true
	}
	if len(seen) != 8 || !seen["a__b"] || !seen["shell"] || !strings.Contains(w, "tools.duplicate(") {
		t.Fatalf("names = %v, warnings = %s", seen, w)
	}
	// Every name leads back to exactly the tool it came from.
	for ref, flat := range m.flat {
		if got := m.byFlat[flat]; got != ref {
			t.Errorf("%s -> %v, want %v", flat, got, ref)
		}
	}
	if _, ok, _ := m.resolve(gjson.Parse(`{"type":"function_call","name":"a__b"}`)); ok {
		t.Error("the client's own a__b was taken for a namespaced tool")
	}
	if ref, ok, _ := m.resolve(gjson.Parse(`{"type":"function_call","name":"b__c"}`)); !ok || ref != (toolRef{Namespace: "a", Name: "b__c"}) {
		t.Errorf("unprefixed call = %v %v", ref, ok)
	}
	_, again, _ := adapt(t, OpenAIResponses, OpenAIChat, body, ToolPolicy{}, Lenient)
	for ref, flat := range m.flat {
		if again.flat[ref] != flat {
			t.Errorf("%v is not stable", ref)
		}
	}
}

func TestAdaptCompactTools(t *testing.T) {
	out, m, _ := adapt(t, OpenAIResponses, OpenAIChat, `{"model":"m","reasoning":{"effort":"high","context":"all_turns"},"input":[
 {"type":"additional_tools","role":"developer","tools":[{"type":"namespace","name":"functions","tools":[{"type":"function","name":"exec"},{"type":"custom","name":"apply_patch"}]},
  {"type":"namespace","name":"web","tools":[{"type":"function","name":"run"}]}]},
 {"type":"message","role":"user","content":"hi"}]}`, ToolPolicy{}, Strict)
	if got := out.Get("tools.#.name").Raw; got != `["exec","apply_patch","web__run"]` {
		t.Fatalf("tools = %s", got)
	}
	if out.Get("input.#").Int() != 1 || out.Get("reasoning").Raw != `{"effort":"high"}` {
		t.Fatalf("body = %s", out.Raw)
	}
	if ref, ok, _ := m.resolve(gjson.Parse(`{"type":"function_call","name":"exec"}`)); ok {
		t.Fatalf("exec needs no restoring: %v", ref)
	}
}

func TestAdaptToolChoice(t *testing.T) {
	body := func(choice string) string {
		return `{"model":"m","input":"x","tools":[{"type":"function","name":"f"},{"type":"custom","name":"p"},{"type":"namespace","name":"n","tools":[{"type":"function","name":"g"}]}],"tool_choice":` + choice + `}`
	}
	for choice, want := range map[string]string{
		`"auto"`:                                         `"auto"`,
		`{"type":"function","name":"f"}`:                 `{"type":"function","name":"f"}`,
		`{"type":"custom","name":"p"}`:                   `{"name":"p","type":"function"}`,
		`{"type":"function","name":"g","namespace":"n"}`: `{"name":"n__g","type":"function"}`,
	} {
		out, _, _ := adapt(t, OpenAIResponses, OpenAIChat, body(choice), ToolPolicy{}, Strict)
		if got := out.Get("tool_choice").Raw; got != want {
			t.Errorf("%s = %s", choice, got)
		}
	}
	allowed := body(`{"type":"allowed_tools","mode":"required","tools":[{"type":"custom","name":"p"},{"type":"namespace","name":"n"}]}`)
	out, _, w := adapt(t, OpenAIResponses, OpenAIChat, allowed, ToolPolicy{}, Strict)
	if out.Get("tool_choice").Raw != `"required"` || out.Get("tools.#.name").Raw != `["p","n__g"]` || !strings.Contains(w, "allowed_tools") {
		t.Fatalf("allowed_tools = %s (%s)", out.Raw, w)
	}
	out, _, _ = adapt(t, OpenAIResponses, OpenAIResponses, allowed, ToolPolicy{Namespaces: ToolExpand}, Strict)
	if out.Get("tool_choice.tools").Raw != `[{"type":"custom","name":"p"},{"name":"n__g","type":"function"}]` || out.Get("tools.#").Int() != 3 {
		t.Fatalf("native allowed_tools = %s", out.Raw)
	}
}

func TestWebSearchPolicy(t *testing.T) {
	responses := `{"model":"m","input":"x","include":["reasoning.encrypted_content","web_search_call.action.sources"],"tools":[{"type":"web_search"}],"tool_choice":{"type":"web_search"}}`
	// Automatic: nothing here, the converter applies the key's compat mode.
	if out, _, _ := adapt(t, OpenAIResponses, OpenAIChat, responses, ToolPolicy{}, Strict); out.Raw != responses {
		t.Fatalf("auto = %s", out.Raw)
	}
	for _, up := range []string{OpenAIChat, OpenAIResponses} {
		out, _, w := adapt(t, OpenAIResponses, up, responses, ToolPolicy{WebSearch: ToolDrop}, Strict)
		if out.Raw != `{"model":"m","input":"x","include":["reasoning.encrypted_content"]}` || w != "tools.web_search(dropped:channel_policy)" {
			t.Fatalf("%s: %s (%s)", up, out.Raw, w)
		}
	}
	out, _, _ := adapt(t, Anthropic, Anthropic, `{"model":"m","tools":[{"name":"f"},{"type":"web_search_20250305","name":"web_search"}],"tool_choice":{"type":"tool","name":"web_search"}}`, ToolPolicy{WebSearch: ToolDrop}, Strict)
	if out.Raw != `{"model":"m","tools":[{"name":"f"}]}` {
		t.Fatalf("anthropic = %s", out.Raw)
	}
	out, _, _ = adapt(t, OpenAIChat, OpenAIChat, `{"model":"m","web_search_options":{}}`, ToolPolicy{WebSearch: ToolDrop}, Strict)
	if out.Raw != `{"model":"m"}` {
		t.Fatalf("chat = %s", out.Raw)
	}
	if _, _, _, err := AdaptTools(OpenAIResponses, OpenAIResponses, []byte(responses), ToolPolicy{WebSearch: ToolReject}, Lenient); err == nil {
		t.Fatal("reject accepted web_search")
	}
	// Dropping works together with the tool rewrite.
	out, _, _ = adapt(t, OpenAIResponses, OpenAIChat, `{"model":"m","input":"x","tools":[{"type":"web_search"},{"type":"custom","name":"p"}]}`, ToolPolicy{WebSearch: ToolDrop}, Strict)
	if out.Get("tools.#.name").Raw != `["p"]` || out.Get("tools.#").Int() != 1 {
		t.Fatalf("combined = %s", out.Raw)
	}
}

func TestToolPolicy(t *testing.T) {
	p := ToolPolicy{Namespaces: ToolExpand, WebSearch: ToolDrop}.Override(ToolPolicy{WebSearch: ToolAuto, CustomTools: ToolOff})
	if p != (ToolPolicy{Namespaces: ToolExpand, WebSearch: ToolAuto, CustomTools: ToolOff}) || p.Validate() != "" || p.Explicit().WebSearch != "" {
		t.Fatalf("policy = %+v", p)
	}
	if f := (ToolPolicy{WebSearch: "native"}).Validate(); f != "webSearch" {
		t.Fatalf("invalid field = %q", f)
	}
}

func TestCustomInput(t *testing.T) {
	for args, want := range map[string]string{
		`{"input":"a\nb"}`: "a\nb", `{"patch":"x"}`: "x", `"bare"`: "bare", `*** Begin Patch`: "*** Begin Patch",
		`{"input":{"a":1}}`: `{"a":1}`, ``: "", `{"a":"1","b":"2"}`: `{"a":"1","b":"2"}`,
	} {
		if got, partial := customInput(args); got != want || partial {
			t.Errorf("%s = %q %v", args, got, partial)
		}
	}
	if _, partial := customInput(`{"input":"rm -rf /tmp/`); !partial {
		t.Error("cut-off input was accepted")
	}
}

func TestInputDecoder(t *testing.T) {
	want := "line\n\"q\" \\ / 中文 😀 é \t end"
	args := strings.ReplaceAll(string(rawJSON(map[string]string{"input": want})), "é", `\u00e9`)
	args = strings.ReplaceAll(args, "😀", `\ud83d\ude00`)
	for size := 1; size <= len(args); size++ {
		var d inputDecoder
		got := ""
		for i := 0; i < len(args); i += size {
			got += d.feed(args[i:min(i+size, len(args))])
		}
		if got != want {
			t.Fatalf("size %d: %q", size, got)
		}
	}
	var d inputDecoder
	if d.feed(`{"other":"x"}`) != "" {
		t.Error("decoded an unknown member")
	}
}

func TestRestoreResponse(t *testing.T) {
	_, m, _ := adapt(t, OpenAIResponses, OpenAIChat, codexRequest, ToolPolicy{}, Strict)
	chat := `{"id":"x","choices":[{"message":{"role":"assistant","content":null,"tool_calls":[
 {"id":"1","type":"function","function":{"name":"collaboration__spawn_agent","arguments":"{\"message\":\"go\"}"}},
 {"id":"2","type":"function","function":{"name":"apply_patch","arguments":"{\"input\":\"p\\n\"}"}},
 {"id":"3","type":"function","function":{"name":"tool_search","arguments":"{\"query\":\"q\"}"}},
 {"id":"4","type":"function","function":{"name":"shell","arguments":"{}"}},
 {"id":"5","type":"function","function":{"name":"spawn_agent","arguments":"{}"}},
 {"id":"6","type":"function","function":{"name":"collaboration__note","arguments":"{\"input\":\"cut"}}]},"finish_reason":"tool_calls"}]}`
	body, _, err := ConvertResponse(OpenAIResponses, OpenAIChat, []byte(chat), "m")
	if err != nil {
		t.Fatal(err)
	}
	out := gjson.GetBytes(m.Restore(body), "output")
	if out.Get("#").Int() != 5 {
		t.Fatalf("output = %s", out.Raw)
	}
	a := out.Array()
	if a[0].Get("namespace").Str != "collaboration" || a[0].Get("name").Str != "spawn_agent" || a[0].Get("encrypted_function_args").Raw != "[]" {
		t.Errorf("namespaced = %s", a[0].Raw)
	}
	if a[1].Get("type").Str != "custom_tool_call" || a[1].Get("input").Str != "p\n" || !strings.HasPrefix(a[1].Get("id").Str, "ctc_") || a[1].Get("arguments").Exists() || a[1].Get("call_id").Str != "2" {
		t.Errorf("custom = %s", a[1].Raw)
	}
	if a[2].Get("type").Str != "tool_search_call" || a[2].Get("arguments.query").Str != "q" || a[2].Get("execution").Str != "client" || a[2].Get("name").Exists() {
		t.Errorf("search = %s", a[2].Raw)
	}
	if a[3].Get("name").Str != "shell" || a[3].Get("namespace").Exists() || a[3].Get("encrypted_function_args").Exists() {
		t.Errorf("plain = %s", a[3].Raw)
	}
	if a[4].Get("namespace").Str != "collaboration" {
		t.Errorf("unprefixed = %s", a[4].Raw)
	}
	var none *ToolMap
	if got := none.Restore(body); !bytes.Equal(got, body) {
		t.Error("a nil map changed the response")
	}
}

// events runs an upstream stream through the client's processor.
func events(t *testing.T, m *ToolMap, upstream, sse string) []gjson.Result {
	t.Helper()
	proc, err := NewStreamProcessor(OpenAIResponses, upstream, "m", true)
	if err != nil {
		t.Fatal(err)
	}
	proc = m.Stream(proc)
	var out bytes.Buffer
	r := NewSSEReader(strings.NewReader(sse))
	for {
		ev, err := r.Next()
		if err == io.EOF {
			break
		}
		b, err := proc.Process(ev)
		if err != nil {
			t.Fatal(err)
		}
		out.Write(b)
	}
	out.Write(proc.Finish())
	var list []gjson.Result
	r = NewSSEReader(&out)
	for {
		ev, err := r.Next()
		if err == io.EOF {
			return list
		}
		e := gjson.ParseBytes(ev.Data)
		if e.Get("type").Str != ev.Name {
			t.Errorf("event %q carries type %q", ev.Name, e.Get("type").Str)
		}
		if n := e.Get("sequence_number"); n.Exists() && n.Int() != int64(len(list)) {
			t.Errorf("event %d has sequence_number %d", len(list), n.Int())
		}
		list = append(list, e)
	}
}

func checkRestoredStream(t *testing.T, list []gjson.Result) {
	t.Helper()
	input, done := "", map[string]gjson.Result{}
	ids := map[string]bool{}
	for _, e := range list {
		switch typ := e.Get("type").Str; typ {
		case "response.output_item.added":
			ids[e.Get("item.id").Str] = true
		case "response.custom_tool_call_input.delta":
			input += e.Get("delta").Str
			if !ids[e.Get("item_id").Str] {
				t.Errorf("unknown item id in %s", e.Raw)
			}
		case "response.custom_tool_call_input.done":
			if e.Get("input").Str != "a\nb" || e.Get("arguments").Exists() {
				t.Errorf("done = %s", e.Raw)
			}
		case "response.output_item.done":
			if !ids[e.Get("item.id").Str] {
				t.Errorf("unknown item id in %s", e.Raw)
			}
			done[e.Get("item.name").Str+e.Get("item.type").Str] = e.Get("item")
		case "response.completed":
			if got := e.Get("response.output.#.type").Raw; got != `["function_call","custom_tool_call","tool_search_call"]` {
				t.Errorf("completed output = %s", got)
			}
		}
	}
	if input != "a\nb" {
		t.Errorf("streamed input = %q", input)
	}
	if it := done["spawn_agentfunction_call"]; it.Get("namespace").Str != "collaboration" || it.Get("arguments").Str != `{"message":"go"}` {
		t.Errorf("namespaced = %s", it.Raw)
	}
	if it := done["apply_patchcustom_tool_call"]; it.Get("input").Str != "a\nb" {
		t.Errorf("custom = %s", it.Raw)
	}
	if it := done["tool_search_call"]; it.Get("arguments.query").Str != "q" {
		t.Errorf("search = %s", it.Raw)
	}
}

func TestRestoreStream(t *testing.T) {
	_, m, _ := adapt(t, OpenAIResponses, OpenAIChat, codexRequest, ToolPolicy{}, Strict)
	call := func(i int, id, name string, args ...string) string {
		s := fmt.Sprintf(`data: {"choices":[{"index":0,"delta":{"tool_calls":[{"index":%d,"id":%q,"type":"function","function":{"name":%q,"arguments":""}}]}}]}`+"\n\n", i, id, name)
		for _, a := range args {
			s += fmt.Sprintf(`data: {"choices":[{"index":0,"delta":{"tool_calls":[{"index":%d,"function":{"arguments":%s}}]}}]}`+"\n\n", i, rawJSON(a))
		}
		return s
	}
	chat := call(0, "1", "collaboration__spawn_agent", `{"message"`, `:"go"}`) +
		call(1, "2", "apply_patch", `{"in`, `put":"a`, `\`, `nb`, `"}`) + call(2, "3", "tool_search", `{"query":"q"}`) +
		`data: {"choices":[{"index":0,"delta":{},"finish_reason":"tool_calls"}]}` + "\n\ndata: {\"choices\":[],\"usage\":{\"prompt_tokens\":1,\"completion_tokens\":2}}\n\ndata: [DONE]\n\n"
	checkRestoredStream(t, events(t, m, OpenAIChat, chat))

	block := func(i int, id, name string, args ...string) string {
		s := fmt.Sprintf("event: content_block_start\ndata: {\"type\":\"content_block_start\",\"index\":%d,\"content_block\":{\"type\":\"tool_use\",\"id\":%q,\"name\":%q,\"input\":{}}}\n\n", i, id, name)
		for _, a := range args {
			s += fmt.Sprintf("event: content_block_delta\ndata: {\"type\":\"content_block_delta\",\"index\":%d,\"delta\":{\"type\":\"input_json_delta\",\"partial_json\":%s}}\n\n", i, rawJSON(a))
		}
		return s + fmt.Sprintf("event: content_block_stop\ndata: {\"type\":\"content_block_stop\",\"index\":%d}\n\n", i)
	}
	anthropic := "event: message_start\ndata: {\"type\":\"message_start\",\"message\":{\"id\":\"m\",\"usage\":{\"input_tokens\":1}}}\n\n" +
		block(0, "1", "collaboration__spawn_agent", `{"message":"go"}`) + block(1, "2", "apply_patch", `{"input":"a\nb"}`) + block(2, "3", "tool_search", `{"query":`, `"q"}`) +
		"event: message_delta\ndata: {\"type\":\"message_delta\",\"delta\":{\"stop_reason\":\"tool_use\"},\"usage\":{\"output_tokens\":3}}\n\nevent: message_stop\ndata: {\"type\":\"message_stop\"}\n\n"
	checkRestoredStream(t, events(t, m, Anthropic, anthropic))

	// A native Responses upstream asked for flat functions: its own events
	// are restored in place.
	var native strings.Builder
	proc := newChatToResponses("m")
	r := NewSSEReader(strings.NewReader(chat))
	for {
		ev, err := r.Next()
		if err == io.EOF {
			break
		}
		b, err := proc.Process(ev)
		if err != nil {
			t.Fatal(err)
		}
		native.Write(b)
	}
	native.Write(proc.Finish())
	checkRestoredStream(t, events(t, m, OpenAIResponses, native.String()))
}

// Codex sends restored calls back on the next turn: they must reach the
// upstream exactly as it produced them.
func TestToolRoundTrip(t *testing.T) {
	_, m, _ := adapt(t, OpenAIResponses, OpenAIChat, codexRequest, ToolPolicy{}, Strict)
	calls := `[{"type":"function_call","id":"fc_1","call_id":"1","name":"collaboration__spawn_agent","arguments":"{\"message\":\"go\"}"},{"type":"function_call","id":"fc_2","call_id":"2","name":"apply_patch","arguments":"{\"input\":\"a\\nb\"}"}]`
	restored := gjson.GetBytes(m.Restore([]byte(`{"output":`+calls+`}`)), "output").Raw
	next, _ := setMembers([]byte(codexRequest), memberEdit{"input", []byte(restored)})
	out, _, _ := adapt(t, OpenAIResponses, OpenAIChat, string(next), ToolPolicy{}, Strict)
	for i, want := range gjson.Parse(calls).Array() {
		got := out.Get(fmt.Sprintf("input.%d", i))
		for _, k := range []string{"type", "call_id", "name", "arguments"} {
			if got.Get(k).Str != want.Get(k).Str {
				t.Errorf("%s = %s, want %s", k, got.Raw, want.Raw)
			}
		}
		if got.Get("namespace").Exists() || got.Get("encrypted_function_args").Exists() {
			t.Errorf("leftovers in %s", got.Raw)
		}
	}
}

// Two streamed calls used to end with the second one's id, name and arguments.
func TestParallelCallsStream(t *testing.T) {
	list := events(t, nil, OpenAIChat, `data: {"choices":[{"index":0,"delta":{"tool_calls":[{"index":0,"id":"1","type":"function","function":{"name":"a","arguments":"{\"x\":1}"}}]}}]}

data: {"choices":[{"index":0,"delta":{"tool_calls":[{"index":1,"id":"2","type":"function","function":{"name":"b","arguments":"{}"}}]}}]}

data: {"choices":[{"index":0,"delta":{},"finish_reason":"tool_calls"}]}

data: [DONE]

`)
	out := list[len(list)-1].Get("response.output")
	if out.Get("#.call_id").Raw != `["1","2"]` || out.Get("#.name").Raw != `["a","b"]` || out.Get("0.arguments").Str != `{"x":1}` {
		t.Fatalf("output = %s", out.Raw)
	}
}
