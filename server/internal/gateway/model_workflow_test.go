package gateway

import (
	"encoding/json"
	"omnigate/internal/protocol"
	"omnigate/internal/routing"
	"strings"
	"testing"
)

func TestWorkflowClassifierPrivacy(t *testing.T) {
	for _, tc := range []struct{ dialect, body, want string }{
		{protocol.OpenAIChat, `{"messages":[{"role":"user","content":"old"},{"role":"user","content":"current"},{"role":"assistant","content":"secret"},{"role":"tool","content":"result"}]}`, "current"},
		{protocol.OpenAIResponses, `{"instructions":"system","input":"string prompt"}`, "string prompt"},
		{protocol.OpenAIResponses, `{"input":[{"role":"developer","content":"system"},{"role":"user","content":[{"type":"input_image","image_url":"secret"},{"type":"input_text","text":"1"},{"type":"input_text","text":"2"}]}]}`, "1\n2"},
		{protocol.Anthropic, `{"messages":[{"role":"user","content":"old"},{"role":"user","content":[{"type":"tool_result","content":"do not forward"}]}]}`, ""},
		{protocol.Anthropic, `{"messages":[{"role":"user","content":[{"type":"text","text":"新问题"},{"type":"image","data":"secret"}]}]}`, "新问题"},
		{protocol.OpenAIResponses, `{"input":"` + strings.Repeat("新", 2099) + `"}`, strings.Repeat("新", 2048)},
	} {
		if got := workflowText([]byte(tc.body), tc.dialect); got != tc.want {
			t.Errorf("got %q", got)
		}
	}
}
func TestWorkflowBoundedChoice(t *testing.T) {
	for content, want := range map[string]int{
		`{"choice":3}`: 3, "```json\n{\"choice\":2}\n```": 2,
		`{"choice":8,"to":"model"}`: 0, `{"choice":1,"choice":2}`: 0, `{"choice":"1"}`: 0, `{"choice":9}`: 0, `{"choice":-1}`: 0, "choose 2": 0,
	} {
		raw, _ := json.Marshal(content)
		got := classifierChoice([]byte(`{"choices":[{"message":{"content":` + string(raw) + `}}]}`))
		if got != want {
			t.Errorf("%s = %d", content, got)
		}
	}
	s := workflowSample{Bytes: 1024, Tools: true, Text: "优化", Protocol: protocol.OpenAIResponses}
	for _, b := range []routing.WorkflowBranch{{Match: "size", Value: "1"}, {Match: "tools"}, {Match: "contains", Value: "优化"}, {Match: "protocol", Value: protocol.OpenAIResponses}} {
		if !s.matches(b) {
			t.Error(b)
		}
	}
	if s.matches(routing.WorkflowBranch{Match: "high"}) || s.matches(routing.WorkflowBranch{Match: "size", Value: "2"}) {
		t.Fatal("wrong path")
	}
}
