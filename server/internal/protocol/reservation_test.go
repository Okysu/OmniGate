package protocol

import (
	"strings"
	"testing"
)

func TestReservationInput(t *testing.T) {
	data := strings.Repeat("A", 1<<20)
	for _, tc := range []struct {
		name, dialect, body string
		allowance           int64
	}{
		{"chat", OpenAIChat, `{"messages":[{"role":"user","content":[{"type":"text","text":"hi"},{"type":"image_url","image_url":{"url":"data:image/png;base64,@"}}]}]}`, 4096},
		{"responses", OpenAIResponses, `{"input":[{"role":"user","content":[{"type":"input_image","image_url":"data:image/jpeg;base64,@"},{"type":"input_image","image_url":"data:image/png;base64,@"}]}]}`, 8192},
		{"anthropic", Anthropic, `{"messages":[{"role":"user","content":[{"type":"tool_result","content":[{"type":"image","source":{"type":"base64","media_type":"image/png","data":"@"}}]}]}]}`, 4096},
		{"audio", OpenAIChat, `{"messages":[{"role":"user","content":[{"type":"input_audio","input_audio":{"format":"wav","data":"@"}}]}]}`, 16384},
		{"quoted", OpenAIChat, `{"messages":[{"role":"user","content":"data:image/png;base64,@"}]}`, 0},
		{"plain", OpenAIChat, `{"messages":[{"role":"user","content":"@"}]}`, 0},
		{"remote", OpenAIChat, `{"messages":[{"role":"user","content":[{"type":"image_url","image_url":{"url":"https://example.org/@"}}]}]}`, 0},
		{"small", OpenAIChat, `{"messages":[{"role":"user","content":[{"type":"image_url","image_url":{"url":"data:image/png;base64,AAAA"}}]}]}`, 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			body := strings.ReplaceAll(tc.body, "@", data)
			want := EstimateTokens(len(body))
			if tc.allowance > 0 {
				want = EstimateTokens(len(strings.ReplaceAll(tc.body, "@", "")))
			}
			text, media := ReservationInput([]byte(body), tc.dialect)
			if text != want || media != tc.allowance {
				t.Fatalf("text=%d media=%d, want %d and %d", text, media, want, tc.allowance)
			}
		})
	}
}
