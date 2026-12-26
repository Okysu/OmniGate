package protocol

import (
	"fmt"
	"strings"
	"testing"

	"github.com/tidwall/gjson"
)

func TestInterleavedAgentCalls(t *testing.T) {
	_, m, _ := adapt(t, OpenAIResponses, OpenAIChat, codexRequest, ToolPolicy{}, Strict)
	// One chunk starts two tools. Later chunks alternate indices.
	list := events(t, m, OpenAIChat, `data: {"choices":[{"delta":{"tool_calls":[{"index":0,"id":"a","function":{"name":"collaboration__spawn_agent","arguments":"{\"msg\":"}},{"index":1,"id":"b","function":{"name":"apply_patch","arguments":"{\"input\":\"a"}}]}}]}

data: {"choices":[{"delta":{"tool_calls":[{"index":0,"function":{"arguments":"\"go\"}"}}]}}]}

data: {"choices":[{"delta":{"tool_calls":[{"index":1,"function":{"arguments":"b\"}"}}]},"finish_reason":"tool_calls"}]}

data: [DONE]

`)
	ids := map[int64]string{}
	var args, patch string
	done := 0
	for _, e := range list {
		i := e.Get("output_index").Int()
		switch e.Get("type").Str {
		case "response.output_item.added":
			ids[i] = e.Get("item.id").Str
		case "response.custom_tool_call_input.delta", "response.function_call_arguments.delta":
			if ids[i] == "" || ids[i] != e.Get("item_id").Str {
				t.Fatalf("wrong delta target: %s", e.Raw)
			}
			if i == 0 {
				args += e.Get("delta").Str
			} else {
				patch += e.Get("delta").Str
			}
		case "response.output_item.done":
			if args != `{"msg":"go"}` || patch != "ab" || ids[i] != e.Get("item.id").Str {
				t.Fatalf("premature or mismatched completion: %s", e.Raw)
			}
			done++
		}
	}
	out := list[len(list)-1].Get("response.output")
	if done != 2 || out.Get("#.call_id").Raw != `["a","b"]` || out.Get("0.arguments").Str != args || out.Get("1.input").Str != patch {
		t.Fatalf("output: %s", out.Raw)
	}
}

func TestAgentSearchPolicyInHistory(t *testing.T) {
	for _, source := range []string{"additional_tools", "tool_search_output"} {
		body := fmt.Sprintf(`{"model":"m","input":[{"role":"user","content":"web_search"},{"type":%q,"execution":"client","call_id":"1","tools":[{"type":"web_search"},{"type":"function","name":"keep"}]}]}`, source)
		for _, up := range []string{OpenAIChat, OpenAIResponses} {
			for _, ns := range []string{ToolAuto, ToolExpand} {
				p := ToolPolicy{WebSearch: ToolReject, Namespaces: ns}
				if _, _, _, err := AdaptTools(OpenAIResponses, up, []byte(body), p, Lenient); err == nil {
					t.Errorf("reject accepted %s on %s (%s)", source, up, ns)
				}
				p.WebSearch = ToolDrop
				out, _, w := adapt(t, OpenAIResponses, up, body, p, Strict)
				if strings.Count(out.Raw, `"web_search"`) != 1 || out.Get("input.0.content").Str != "web_search" ||
					!strings.Contains(out.Raw, `"keep"`) || !strings.Contains(w, "tools.web_search") {
					t.Fatalf("drop %s: %s (%s)", source, out.Raw, w)
				}
				if up == OpenAIChat {
					if _, _, err := ConvertRequest(OpenAIResponses, up, []byte(out.Raw), "m", "", Strict); err != nil {
						t.Fatal(err)
					}
				}
			}
		}
	}
	body := `{"model":"m","input":[{"type":"web_search_call","id":"ws_1","status":"completed"},{"role":"user","content":"hi"}],"include":["web_search_call.action.sources"],"tools":[{"type":"function","name":"f"},{"type":"web_search"}],"tool_choice":{"type":"allowed_tools","mode":"required","tools":[{"type":"web_search"}]}}`
	for _, up := range []string{OpenAIChat, OpenAIResponses} {
		out, m, _ := adapt(t, OpenAIResponses, up, body, ToolPolicy{WebSearch: ToolDrop}, Strict)
		if strings.Contains(out.Raw, "web_search") || out.Get("tool_choice").Str != "none" {
			t.Fatalf("dangling search or broadened allow list: %s", out.Raw)
		}
		if got := m.Restore([]byte(`{"output":[{"type":"function_call","name":"f"}]}`)); gjson.GetBytes(got, "output").Raw != "[]" {
			t.Fatalf("dropped the last allowed tool but allowed f: %s", got)
		}
		if up == OpenAIChat {
			if _, _, err := ConvertRequest(OpenAIResponses, up, []byte(out.Raw), "m", "", Strict); err != nil {
				t.Fatal(err)
			}
		}
	}
	local := `{"model":"m","input":"web_search","tools":[{"type":"function","name":"web_search"}],"tool_choice":{"type":"function","name":"web_search"}}`
	out, _, w := adapt(t, OpenAIResponses, OpenAIResponses, local, ToolPolicy{WebSearch: ToolReject}, Strict)
	if out.Raw != local || w != "" {
		t.Fatalf("mistook a local function for hosted search: %s (%s)", out.Raw, w)
	}
}

func TestAgentAllowedToolsScope(t *testing.T) {
	body := `{"model":"m","input":[{"type":"function_call","namespace":"functions","name":"old","call_id":"x","arguments":"{}"},{"type":"function_call_output","call_id":"x","output":"ok"}],"tools":[{"type":"function","name":"top"},{"type":"namespace","name":"functions","tools":[{"type":"function","name":"keep"}]},{"type":"namespace","name":"mail","tools":[{"type":"function","name":"send"}]}],"tool_choice":{"type":"allowed_tools","mode":"required","tools":[{"type":"namespace","name":"functions"}]}}`
	for _, up := range []string{OpenAIChat, OpenAIResponses} {
		out, m, _ := adapt(t, OpenAIResponses, up, body, ToolPolicy{Namespaces: ToolExpand}, Strict)
		names := out.Get("tools.#.name")
		if up == OpenAIResponses {
			names = out.Get("tool_choice.tools.#.name")
		}
		if names.Raw != `["keep"]` || out.Get("input.0.name").Str != "old" {
			t.Errorf("wrong scope or lost history: %s", out.Raw)
		}
		calls := `{"output":[{"type":"function_call","name":"send"},{"type":"function_call","name":"mail__send"},{"type":"function_call","name":"top"},{"type":"function_call","name":"old"},{"type":"function_call","name":"keep"}]}`
		if got := gjson.GetBytes(m.Restore([]byte(calls)), "output.#.name").Raw; got != `["keep"]` {
			t.Errorf("restored forbidden calls: %s", got)
		}
		list := events(t, m, OpenAIChat, `data: {"choices":[{"delta":{"tool_calls":[{"index":0,"id":"bad","function":{"name":"send","arguments":"{\"private\":1}"}},{"index":1,"id":"ok","function":{"name":"keep","arguments":"{}"}}]},"finish_reason":"tool_calls"}]}

data: [DONE]

`)
		for _, e := range list {
			if strings.Contains(e.Raw, "private") || strings.Contains(e.Raw, "bad") || strings.Contains(e.Raw, "send") {
				t.Fatalf("forbidden stream data: %s", e.Raw)
			}
			if i := e.Get("output_index"); i.Exists() && i.Int() != 0 {
				t.Fatalf("gap in visible output indices: %s", e.Raw)
			}
		}
		if list[len(list)-1].Get("response.output.#.name").Raw != `["keep"]` {
			t.Fatal("lost allowed call")
		}
	}
}

func TestAgentTruncatedCustom(t *testing.T) {
	_, m, _ := adapt(t, OpenAIResponses, OpenAIChat, codexRequest, ToolPolicy{}, Strict)
	for _, args := range []string{`{"inp`, `{"patch":"x`, `"unfinished`, `*** Begin Patch`} {
		call := fmt.Sprintf(`{"name":"apply_patch","arguments":%s}`, rawJSON(args))
		chunk := fmt.Sprintf(`data: {"choices":[{"delta":{"tool_calls":[{"id":"a","index":0,"function":%s}]},"finish_reason":"length"}]}`, call)
		list := events(t, m, OpenAIChat, chunk+"\n\ndata: [DONE]\n\n")
		for _, e := range list {
			if strings.HasSuffix(e.Get("type").Str, ".done") {
				t.Errorf("truncated %q: %s", args, e.Raw)
			}
		}
		last := list[len(list)-1]
		if last.Get("type").Str != "response.incomplete" || last.Get("response.output.#").Int() != 0 {
			t.Errorf("truncated final output: %s", last.Raw)
		}
		body := fmt.Sprintf(`{"status":"incomplete","output":[{"type":"function_call","name":"apply_patch","arguments":%s}]}`, rawJSON(args))
		if got := gjson.GetBytes(m.Restore([]byte(body)), "output").Raw; got != "[]" {
			t.Errorf("truncated unary output: %s", got)
		}
	}
	for _, args := range []string{`{"inp`, `{"patch":"x`, `"unfinished`} {
		if _, partial := customInput(args); !partial {
			t.Errorf("not recognized as partial: %q", args)
		}
	}
}

func TestAgentNativeNestedCustom(t *testing.T) {
	body := `{"model":"m","input":[{"type":"custom_tool_call","namespace":"edits","name":"patch","input":"edit","call_id":"1"},{"type":"custom_tool_call_output","call_id":"1","output":"ok"}],"tools":[{"type":"namespace","name":"edits","tools":[{"type":"custom","name":"patch"}]},{"type":"function","name":"patch"}],"tool_choice":{"type":"custom","name":"patch","namespace":"edits"}}`
	out, m, _ := adapt(t, OpenAIResponses, OpenAIResponses, body, ToolPolicy{CustomTools: ToolExpand}, Strict)
	if out.Get("tools.0.tools.0.type").Str != "function" || out.Get("tools.0.tools.0.name").Str != "patch" ||
		out.Get("input.0.namespace").Str != "edits" || out.Get("input.0.name").Str != "patch" || out.Get("input.0.type").Str != "function_call" ||
		out.Get("tool_choice.namespace").Str != "edits" || out.Get("tool_choice.name").Str != "patch" || out.Get("tool_choice.type").Str != "function" {
		t.Fatalf("declaration, history and target disagree: %s", out.Raw)
	}
	response := `{"output":[{"type":"function_call","name":"patch","namespace":"edits","arguments":"{\"input\":\"ok\"}"},{"type":"function_call","name":"patch","arguments":"{}"}]}`
	got := gjson.GetBytes(m.Restore([]byte(response)), "output")
	if got.Get("0.type").Str != "custom_tool_call" || got.Get("0.input").Str != "ok" || got.Get("0.namespace").Str != "edits" || got.Get("1.type").Str != "function_call" {
		t.Fatal(got.Raw)
	}
	for _, source := range []string{"additional_tools", "tool_search_output"} {
		compact := fmt.Sprintf(`{"model":"m","input":[{"type":%q,"tools":%s}]}`, source, gjson.Get(body, "tools").Raw)
		out, m, _ := adapt(t, OpenAIResponses, OpenAIResponses, compact, ToolPolicy{CustomTools: ToolExpand}, Strict)
		if out.Get("tools").Exists() || out.Get("input.0.tools.0.tools.0.type").Str != "function" ||
			gjson.GetBytes(m.Restore([]byte(response)), "output").Raw != got.Raw {
			t.Fatalf("broken inline tool mapping for %s: %s", source, out.Raw)
		}
	}
}

func TestAgentInitialCustomDelta(t *testing.T) {
	_, m, _ := adapt(t, OpenAIResponses, OpenAIResponses, codexRequest, ToolPolicy{CustomTools: ToolExpand}, Strict)
	var stream strings.Builder
	for _, data := range []string{
		`{"sequence_number":0,"type":"response.output_item.added","output_index":0,"item":{"id":"fc_1","type":"function_call","name":"apply_patch","arguments":"{\"input\":\"abc"}}`,
		`{"sequence_number":1,"type":"response.function_call_arguments.delta","output_index":0,"item_id":"fc_1","delta":"def\"}"}`,
		`{"sequence_number":2,"type":"response.function_call_arguments.done","output_index":0,"item_id":"fc_1","arguments":"{\"input\":\"abcdef\"}"}`,
		`{"sequence_number":3,"type":"response.output_item.done","output_index":0,"item":{"id":"fc_1","type":"function_call","name":"apply_patch","arguments":"{\"input\":\"abcdef\"}"}}`,
	} {
		stream.Write(FormatEvent(gjson.Get(data, "type").Str, []byte(data)))
	}
	var input, done string
	for _, e := range events(t, m, OpenAIResponses, stream.String()) {
		switch e.Get("type").Str {
		case "response.custom_tool_call_input.delta":
			if e.Get("item").Exists() || e.Get("item_id").Str != "ctc_1" {
				t.Fatalf("invalid delta: %s", e.Raw)
			}
			input += e.Get("delta").Str
		case "response.custom_tool_call_input.done":
			done = e.Get("input").Str
		}
	}
	if input != "abcdef" || input != done {
		t.Errorf("deltas %q differ from done %q", input, done)
	}
}
