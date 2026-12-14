package protocol

import (
	"bytes"
	"strings"

	"github.com/tidwall/gjson"
)

// ReservationInput separates text from inline media for a temporary wallet
// hold only. Never use it for accounting or to infer reported cache hits.
func ReservationInput(body []byte, dialect string) (text, media int64) {
	if !bytes.Contains(body, []byte(";base64,")) && !bytes.Contains(body, []byte(`"base64"`)) && !bytes.Contains(body, []byte(`"input_audio"`)) {
		return EstimateTokens(len(body)), 0
	}
	path := "messages"
	if dialect == OpenAIResponses {
		path = "input"
	}
	messages := gjson.GetBytes(body, path)
	if !messages.IsArray() {
		return EstimateTokens(len(body)), 0
	}
	remaining := len(body)
	count := func(part gjson.Result) {
		var data string
		audio := false
		switch part.Get("type").Str {
		case "image_url", "input_image":
			url := part.Get("image_url")
			if url.IsObject() {
				url = url.Get("url")
			}
			prefix, payload, ok := strings.Cut(url.Str, ";base64,")
			if !ok || !strings.HasPrefix(prefix, "data:image/") {
				return
			}
			data = payload
		case "image":
			if part.Get("source.type").Str != "base64" || !strings.HasPrefix(part.Get("source.media_type").Str, "image/") {
				return
			}
			data = part.Get("source.data").Str
		case "input_audio":
			data = part.Get("input_audio.data").Str
			audio = true
		default:
			return
		}
		// Charge a conservative allowance per image or by audio size without
		// decoding uploads. Small parts never increase the original estimate.
		n := len(data)
		if n <= 4*4096 {
			return
		}
		remaining -= n
		tokens := int64(4096)
		if audio {
			tokens = max(tokens, int64((n+63)/64))
		}
		media += tokens
	}
	parts := func(content gjson.Result, toolResults bool) {
		if !content.IsArray() {
			return
		}
		content.ForEach(func(_, part gjson.Result) bool {
			if toolResults && part.Get("type").Str == "tool_result" {
				nested := part.Get("content")
				if nested.IsArray() {
					nested.ForEach(func(_, item gjson.Result) bool { count(item); return true })
				}
			} else {
				count(part)
			}
			return true
		})
	}
	messages.ForEach(func(_, msg gjson.Result) bool {
		if dialect == OpenAIResponses && msg.Get("type").Str == "function_call_output" {
			parts(msg.Get("output"), false)
		} else if msg.Get("role").Str != "" {
			parts(msg.Get("content"), dialect == Anthropic)
		}
		return true
	})
	return EstimateTokens(remaining), media
}
