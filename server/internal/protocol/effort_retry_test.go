package protocol

import (
	"strings"
	"testing"
)

func TestEffortRejection(t *testing.T) {
	for _, c := range []struct{ msg, want string }{
		{`{"error":{"param":"reasoning.effort","code":"unsupported_value","message":"Unsupported value: 'max' is not supported. Supported values are: 'low', 'medium', 'high', 'xhigh'."}}`, "xhigh"},
		{`{"error":{"message":"reasoning_effort max is not supported"}}`, "high"},
		{`{"type":"response.failed","response":{"error":{"message":"output_config.effort must be one of low, medium"}}}`, "medium"},
		{`{"error":{"message":"reasoning.effort 仅支持 low、high"}}`, "high"},
		{`{"error":{"message":"reasoning.effort xhigh is not supported. Supported values are: low, high"}}`, ""},
		{`{"error":{"message":"unsupported parameter: reasoning_effort max"}}`, ""},
		{`{"error":{"message":"reasoning.effort must be one of low, high, max"}}`, ""},
		{`{"error":{"message":"unsupported value: max","param":"max_tokens"}}`, ""},
		{`{"error":{"param":"reasoning.effort","message":"unsupported value: xhigh"}}`, ""},
		{`{"error":{"message":"reasoning.effort max"}}`, ""},
		{`{"error":{"message":"quota exceeded"}}`, ""},
	} {
		if got := RejectedEffort([]byte(c.msg), "max"); got != c.want {
			t.Errorf("%s => %q want %q", c.msg, got, c.want)
		}
	}
}

func TestPreserveDomesticEffort(t *testing.T) {
	for _, m := range []string{"glm-5.3-flash", "deepseek-v4.1-flash", "minimax-m4", "custom"} {
		for _, level := range effortLevels {
			for _, d := range []string{OpenAIResponses, OpenAIChat} {
				body := []byte(`{"model":"m","messages":[{"role":"user","content":"hi"}],"max_tokens":1024,"thinking":{"type":"adaptive"},"output_config":{"effort":"` + level + `"}}`)
				out, w, err := ConvertRequest(Anthropic, d, body, m, "", Strict)
				if err != nil || len(w) > 0 || LogEffort(d, out) != level {
					t.Errorf("%s %s %s %s %v %v", m, d, level, out, w, err)
				}
			}
		}
	}
}

func TestReasoningUsagePresence(t *testing.T) {
	for _, c := range []struct {
		detail   string
		want     int64
		reported bool
	}{
		{"", 0, false},
		{`,"output_tokens_details":{}`, 0, false},
		{`,"output_tokens_details":{"reasoning_tokens":0},"reasoning_tokens":3`, 0, true},
		{`,"output_tokens_details":{"reasoning_tokens":6}`, 6, true},
		{`,"completion_tokens_details":{"reasoning_tokens":5}`, 5, true},
		{`,"reasoning_tokens":2`, 2, true},
	} {
		p, err := NewStreamProcessor(Anthropic, OpenAIResponses, "glm-5.3-flash", true)
		if err != nil {
			t.Fatal(err)
		}
		ev := `{"type":"response.completed","response":{"status":"completed","usage":{"input_tokens":112,"output_tokens":54` + c.detail + `}}}`
		if _, err = p.Process(&Event{Data: []byte(ev)}); err != nil {
			t.Fatal(err)
		}
		u, ok := p.Usage()
		if !ok || u.Output != 54 || u.Reasoning != c.want || u.ReasoningReported != c.reported {
			t.Errorf("%s: %+v", ev, u)
		}
	}
	for _, d := range []string{OpenAIChat, OpenAIResponses, Anthropic} {
		body := []byte(`{"reasoning":{"summary":"auto","effort":"max"},"output_config":{"effort":"max","format":{}},"reasoning_effort":"max","messages":[{"content":"max"}]}`)
		out, err := WithEffort(d, body, "high")
		if err != nil || LogEffort(d, out) != "high" || !strings.Contains(string(out), `"content":"max"`) || !strings.Contains(string(out), `"summary":"auto"`) {
			t.Errorf("%s %s %v", d, out, err)
		}
	}
}
