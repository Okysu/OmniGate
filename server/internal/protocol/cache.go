package protocol

import (
	"bytes"
	"encoding/json"
)

var ephemeral = json.RawMessage(`{"type":"ephemeral"}`)

// AddCacheControl marks the prompt cache breakpoints of a request converted
// to Anthropic Messages (docs/contracts/plugin-routes.md §13.4): the system
// prompt (or the last tool) and the last block of the two latest user
// messages. The previous turn's breakpoint lets the next request find the
// prefix it already paid to write. A body it cannot read is returned as is.
func AddCacheControl(body []byte) []byte {
	var m struct {
		System   json.RawMessage   `json:"system"`
		Tools    []json.RawMessage `json:"tools"`
		Messages []json.RawMessage `json:"messages"`
	}
	if json.Unmarshal(body, &m) != nil {
		return body
	}
	var edits []memberEdit
	if s, ok := markContent(m.System); ok {
		edits = append(edits, memberEdit{"system", s})
	} else if n := len(m.Tools); n > 0 {
		if t, ok := setMember(m.Tools[n-1], "cache_control", ephemeral); ok {
			m.Tools[n-1] = t
			if b, err := json.Marshal(m.Tools); err == nil {
				edits = append(edits, memberEdit{"tools", b})
			}
		}
	}
	marked := 0
	for i := len(m.Messages) - 1; i >= 0 && marked < 2; i-- {
		var msg AnthropicMessage
		if json.Unmarshal(m.Messages[i], &msg) != nil || msg.Role != "user" {
			continue
		}
		if c, ok := markContent(msg.Content); ok {
			if b, ok := setMember(m.Messages[i], "content", c); ok {
				m.Messages[i] = b
				marked++
			}
		}
	}
	if marked > 0 {
		if b, err := json.Marshal(m.Messages); err == nil {
			edits = append(edits, memberEdit{"messages", b})
		}
	}
	if len(edits) == 0 {
		return body
	}
	out, err := setMembers(body, edits...)
	if err != nil {
		return body
	}
	return out
}

func setMember(obj json.RawMessage, name string, value []byte) (json.RawMessage, bool) {
	return editMembers(obj, memberEdit{name, value})
}

// markContent marks the last cacheable block of a string or block list.
// Empty text and thinking blocks cannot carry a breakpoint.
func markContent(raw json.RawMessage) (json.RawMessage, bool) {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 {
		return nil, false
	}
	if raw[0] == '"' {
		var s string
		if json.Unmarshal(raw, &s) != nil || s == "" {
			return nil, false
		}
		b, err := json.Marshal([]AnthropicBlock{{Type: "text", Text: s, CacheControl: ephemeral}})
		return b, err == nil
	}
	var blocks []json.RawMessage
	if json.Unmarshal(raw, &blocks) != nil {
		return nil, false
	}
	for i := len(blocks) - 1; i >= 0; i-- {
		var b struct{ Type, Text string }
		if json.Unmarshal(blocks[i], &b) != nil || b.Type == "thinking" || b.Type == "redacted_thinking" || b.Type == "text" && b.Text == "" {
			continue
		}
		var ok bool
		if blocks[i], ok = setMember(blocks[i], "cache_control", ephemeral); !ok {
			return nil, false
		}
		out, err := json.Marshal(blocks)
		return out, err == nil
	}
	return nil, false
}
