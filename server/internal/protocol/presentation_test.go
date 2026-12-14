package protocol

import (
	"strings"
	"testing"

	"github.com/tidwall/gjson"
)

func TestPresentationAcrossProtocols(t *testing.T) {
	for _, tc := range []struct{ from, to, model, extra, path, want, warn string }{
		{OpenAIResponses, Anthropic, "claude-opus-5-5", `"reasoning":{"summary":"auto"}`, "thinking.display", "summarized", ""},
		{OpenAIResponses, Anthropic, "claude-sonnet-5-5", `"reasoning":{"summary":"detailed","effort":"max"}`, "thinking.display", "summarized", "reasoning.summary(detailed->summarized)"},
		{OpenAIResponses, Anthropic, "claude-sonnet-5-5", `"reasoning":{"summary":"auto","effort":"none"}`, "thinking.display", "", "reasoning.summary,reasoning_effort(none->between_tools)"},
		{OpenAIResponses, Anthropic, "glm-5.3-flash", `"reasoning":{"summary":"auto","effort":"high"}`, "thinking.display", "", "max_tokens(raised_for_thinking),reasoning.summary"},
		{OpenAIResponses, OpenAIChat, "m", `"reasoning":{"summary":"auto"}`, "reasoning", "", "reasoning.summary"},
		{Anthropic, OpenAIResponses, "gpt-6.3-astra", `"thinking":{"type":"adaptive","display":"omitted"}`, "reasoning.summary", "", ""},
		{Anthropic, OpenAIResponses, "gpt-6.3-astra", `"thinking":{"type":"adaptive","display":"summarized"}`, "reasoning.summary", "auto", ""},
	} {
		input := `"input":"hi"`
		if tc.from == Anthropic {
			input = `"messages":[{"role":"user","content":"hi"}],"max_tokens":1000`
		}
		out, w, err := ConvertRequest(tc.from, tc.to, []byte(`{"model":"alias",`+input+","+tc.extra+"}"), tc.model, "", Strict)
		if err != nil || gjson.GetBytes(out, tc.path).String() != tc.want || strings.Join(w, ",") != tc.warn {
			t.Errorf("%+v: %s %v %v", tc, out, w, err)
		}
	}
}

func TestVerbosityAndFormatRoundTrip(t *testing.T) {
	body := []byte(`{"input":"hi","text":{"verbosity":"low","format":{"type":"json_schema","name":"test","strict":true,"schema":{"type":"object"}}}}`)
	mid, w, err := ConvertRequest(OpenAIResponses, OpenAIChat, body, "m", "", Strict)
	if err != nil || len(w) > 0 || gjson.GetBytes(mid, "verbosity").String() != "low" {
		t.Fatalf("%s %v %v", mid, w, err)
	}
	out, w, err := ConvertRequest(OpenAIChat, OpenAIResponses, mid, "m", "", Strict)
	if err != nil || len(w) > 0 || gjson.GetBytes(out, "text.verbosity").String() != "low" || !gjson.GetBytes(out, "text.format.strict").Bool() {
		t.Fatalf("%s %v %v", out, w, err)
	}
}

func TestToolFlagsRoundTrip(t *testing.T) {
	for _, flag := range []string{"true", "false"} {
		for _, choice := range []string{"none", "auto"} {
			body := []byte(`{"input":"hi","tools":[{"type":"function","name":"read","strict":` + flag + `,"parameters":{"type":"object","properties":{},"additionalProperties":false}}],"parallel_tool_calls":` + flag + `,"tool_choice":"` + choice + `"}`)
			mid, w, err := ConvertRequest(OpenAIResponses, Anthropic, body, "pool/claude-sonnet-5-5", "", Strict)
			disable := gjson.GetBytes(mid, "tool_choice.disable_parallel_tool_use")
			if err != nil || len(w) > 0 || gjson.GetBytes(mid, "tools.0.strict").String() != flag || (choice == "none" && disable.Exists()) || (choice == "auto" && (!disable.Exists() || disable.String() == flag)) {
				t.Fatalf("%s %v %v", mid, w, err)
			}
			out, w, err := ConvertRequest(Anthropic, OpenAIResponses, mid, "gpt-6.3-astra", "", Strict)
			if err != nil || len(w) > 0 || gjson.GetBytes(out, "tools.0.strict").String() != flag || (choice == "auto" && gjson.GetBytes(out, "parallel_tool_calls").String() != flag) {
				t.Fatalf("%s %v %v", out, w, err)
			}
		}
	}
}

func TestLogEffort(t *testing.T) {
	for _, tc := range []struct{ dialect, body, want string }{
		{OpenAIChat, `{"reasoning_effort":"max"}`, "max"},
		{OpenAIResponses, `{"reasoning":{"effort":"xhigh"}}`, "xhigh"},
		{Anthropic, `{"thinking":{"type":"adaptive"},"output_config":{"effort":"max"}}`, "max"},
		{Anthropic, `{"thinking":{"type":"enabled","budget_tokens":24576}}`, "budget:24576"},
		{Anthropic, `{"thinking":{"type":"disabled"}}`, "disabled"},
		{OpenAIChat, `{"messages":[{"content":"high"}]}`, "default"},
		{OpenAIChat, `{"reasoning_effort":"user-provided text"}`, "unknown"},
		{OpenAIEmbeddings, `{}`, ""},
	} {
		if got := LogEffort(tc.dialect, []byte(tc.body)); got != tc.want {
			t.Errorf("%s: got %q want %q", tc.body, got, tc.want)
		}
	}
}
