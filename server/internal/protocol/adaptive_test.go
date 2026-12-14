package protocol

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/tidwall/gjson"
)

func TestAdaptiveEffort(t *testing.T) {
	for _, level := range []string{"low", "medium", "high", "xhigh", "max"} {
		for dialect, body := range map[string]string{
			OpenAIChat:      `{"model":"alias","messages":[{"role":"user","content":"hi"}],"max_tokens":1000,"reasoning_effort":"` + level + `","response_format":{"type":"json_schema","json_schema":{"name":"answer","schema":{"type":"object","properties":{},"additionalProperties":false}}}}`,
			OpenAIResponses: `{"model":"alias","input":"hi","max_output_tokens":1000,"reasoning":{"effort":"` + level + `"},"include":["reasoning.encrypted_content"]}`,
		} {
			for _, model := range []string{"account/claude-opus-5-5", "claude-sonnet-5.5"} {
				out, w, err := ConvertRequest(dialect, Anthropic, []byte(body), model, "", Strict)
				var a AnthropicRequest
				if err != nil || len(w) != 0 || json.Unmarshal(out, &a) != nil || a.MaxTokens != 1000 || a.Thinking == nil || a.Thinking.Type != "adaptive" || gjson.GetBytes(out, "thinking.budget_tokens").Exists() || gjson.GetBytes(out, "output_config.effort").String() != level || (dialect == OpenAIChat && a.OutputConfig["format"] == nil) {
					t.Fatalf("%s %s %s: %s %v %v", dialect, model, level, out, w, err)
				}
			}
		}
	}
}

func TestClaudeEffortCompatibility(t *testing.T) {
	for _, tc := range []struct{ model, level, mode, want, warning string }{
		{"claude-opus-4-6", "xhigh", "adaptive", "max", "xhigh->max"},
		{"claude-sonnet-4-6", "max", "adaptive", "max", ""},
		{"claude-opus-5-5", "none", "adaptive", "low", "none->adaptive.low"},
		{"claude-sonnet-5-5", "none", "between_tools", "", "none->between_tools"},
		{"claude-opus-4-8", "none", "disabled", "", ""},
		{"claude-sonnet-5-5", "minimal", "adaptive", "low", "minimal->low"},
		{"claude-sonnet-5-5", "", "", "", ""},
	} {
		body := `{"model":"alias","messages":[{"role":"user","content":"hi"}],"reasoning_effort":"` + tc.level + `"}`
		out, w, err := ChatToAnthropicRequest([]byte(body), tc.model, Strict)
		if err != nil || gjson.GetBytes(out, "thinking.type").String() != tc.mode || gjson.GetBytes(out, "output_config.effort").String() != tc.want || (tc.warning == "" && len(w) > 0) || !strings.Contains(strings.Join(w, ","), tc.warning) {
			t.Errorf("%+v: %s %v %v", tc, out, w, err)
		}
	}
}

func TestClaudeEffortToGPT(t *testing.T) {
	for _, level := range []string{"xhigh", "max"} {
		for dialect, path := range map[string]string{OpenAIChat: "reasoning_effort", OpenAIResponses: "reasoning.effort"} {
			body := `{"model":"claude-sonnet-5-5","messages":[{"role":"user","content":"hi"}],"max_tokens":1024,"thinking":{"type":"adaptive"},"output_config":{"effort":"` + level + `"}}`
			out, w, err := ConvertRequest(Anthropic, dialect, []byte(body), "pool/gpt-6.3-astra", "max_tokens", Strict)
			if err != nil || len(w) > 0 || gjson.GetBytes(out, path).String() != level {
				t.Errorf("%s: %s %v %v", dialect, out, w, err)
			}
		}
	}
}
