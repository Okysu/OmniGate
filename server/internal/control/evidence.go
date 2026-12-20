package control

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"
	"unicode/utf8"

	"omnigate/internal/protocol"
)

const defaultReviewChars = 24000

func digest(data []byte) string {
	h := sha256.Sum256(data)
	return hex.EncodeToString(h[:])
}

// Hash complete inputs locally. The reviewer only receives links between
// events in the same window, never persistent hashes of user messages.
type evidenceMeta struct {
	Body      string `json:"body"`
	Turn      string `json:"turn,omitempty"`
	Tool      bool   `json:"tool,omitempty"`
	Truncated bool   `json:"truncated,omitempty"`
}

func ends(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	if n < 3 {
		return "…"
	}
	r := []rune(s)
	head := (n - 1) / 3
	return string(r[:head]) + "…" + string(r[len(r)-(n-1-head):])
}

// Keep message boundaries. Anthropic tool_result blocks can have role=user;
// they are not a new instruction, even if they contain quoted prompts.
func requestExcerpt(raw []byte, fallback string, limit int) (string, string) {
	var root map[string]any
	_ = json.Unmarshal(raw, &root)
	meta := evidenceMeta{Body: digest(raw)}
	var user, assistant, tool, context string
	add := func(role string, v any) {
		text := strings.TrimSpace(extractFields(map[string]any{"input": v}))
		if text == "" {
			return
		}
		switch role {
		case "user":
			user = text
			meta.Tool = false
		case "assistant":
			assistant = text
		case "tool":
			tool = text
			meta.Tool = true
		case "system", "developer":
			context = role + ": " + text
		}
	}
	for _, key := range []string{"system", "instructions"} {
		add("system", root[key])
	}
	for _, key := range []string{"prompt", "query", "messages", "input"} {
		switch v := root[key].(type) {
		case string:
			add("user", v)
		case []any:
			for _, item := range v {
				msg, ok := item.(map[string]any)
				if !ok {
					continue
				}
				role, _ := msg["role"].(string)
				switch msg["type"] {
				case "function_call_output", "function_call", "tool_result", "tool_use", "custom_tool_call_output":
					add("tool", msg)
					continue
				case "input_text":
					role = "user"
				}
				content := msg["content"]
				if blocks, ok := content.([]any); ok {
					var plain []any
					for _, b := range blocks {
						obj, _ := b.(map[string]any)
						switch obj["type"] {
						case "tool_result", "tool_use":
							add("tool", b)
						default:
							plain = append(plain, b)
						}
					}
					content = plain
				}
				if content == nil {
					content = msg["text"]
				}
				add(role, content)
			}
		}
	}
	if user != "" {
		meta.Turn = digest([]byte(strings.Join(strings.Fields(user), " ")))
	}
	// Spend unused context budget on the latest user turn. Never let a
	// developer preamble or an agent's large tool result crowd it out.
	parts := []string{}
	left := limit
	appendPart := func(label, text string, budget int) {
		if text == "" {
			return
		}
		line := label + protocol.Redact(strings.Join(strings.Fields(strings.ReplaceAll(text, "\x00", "")), " "))
		if len(parts) > 0 {
			left--
		}
		n := min(budget, left)
		if n < len(label)+3 {
			meta.Truncated = true
			return
		}
		clipped := ends(line, n)
		// Keep role attribution even when very little space remains.
		if clipped != line {
			meta.Truncated = true
			clipped = label + ends(strings.TrimPrefix(line, label), n-len(label))
		}
		parts = append(parts, clipped)
		left -= utf8.RuneCountInString(clipped)
	}
	reserved := 0
	if assistant != "" {
		reserved += limit / 5
	}
	if tool != "" {
		reserved += limit / 8
	}
	if context != "" {
		reserved += limit / 8
	}
	appendPart("user: ", user, limit-reserved)
	appendPart("assistant: ", assistant, max(limit/5, left-limit/4))
	appendPart("tool: ", tool, max(limit/8, left-limit/8))
	appendPart("", context, left)
	if len(parts) == 0 {
		appendPart("", fallback, limit)
	}
	excerpt := strings.Join(parts, "\n")
	meta.Truncated = meta.Truncated || utf8.RuneCountInString(fallback) > utf8.RuneCountInString(excerpt)
	b, _ := json.Marshal(meta)
	return excerpt, string(b)
}
