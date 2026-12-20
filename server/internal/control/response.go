package control

import (
	"context"
	"encoding/json"
	"log/slog"
	"strings"
	"sync"
	"time"

	"omnigate/internal/protocol"
)

// ResponseSample is opt-in. Only the gateway writes text. The asynchronous
// Jev worker and gateway can finish in either order, without waiting for
// each other. A later window may use the reply; never change a past verdict.
type ResponseSample struct {
	text  strings.Builder
	mu    sync.Mutex
	ready string
	save  func(string)
}

// Observe accepts a unary response or an upstream SSE data frame. Ignore
// reasoning, tool arguments, media, and all unrecognized response shapes.
func (r *ResponseSample) Observe(data []byte) {
	const maxBytes = 4096
	if r.text.Len() >= maxBytes || len(data) > 1<<20 {
		return
	}
	var msg struct {
		Type    string
		Delta   json.RawMessage
		Choices []struct{ Message, Delta struct{ Content string } }
		Content []struct{ Type, Text string }
		Output  []struct {
			Type    string
			Content []struct{ Type, Text string }
		}
	}
	if json.Unmarshal(data, &msg) != nil {
		return
	}
	appendText := func(v string) {
		if strings.HasPrefix(strings.ToLower(strings.TrimSpace(v)), "data:") {
			return
		}
		r.text.WriteString(v[:min(len(v), maxBytes-r.text.Len())])
	}
	switch msg.Type {
	case "response.output_text.delta":
		var v string
		if json.Unmarshal(msg.Delta, &v) == nil {
			appendText(v)
		}
	case "content_block_delta":
		var v struct{ Type, Text string }
		if json.Unmarshal(msg.Delta, &v) == nil && v.Type == "text_delta" {
			appendText(v.Text)
		}
	default:
		if len(msg.Choices) > 0 {
			appendText(msg.Choices[0].Message.Content)
			appendText(msg.Choices[0].Delta.Content)
		}
		for _, c := range msg.Content {
			if c.Type == "text" {
				appendText(c.Text)
			}
		}
		for _, o := range msg.Output {
			if o.Type == "message" {
				for _, c := range o.Content {
					if c.Type == "output_text" {
						appendText(c.Text)
					}
				}
			}
		}
	}
}

func (r *ResponseSample) Finish() {
	text := clip(protocol.Redact(strings.ToValidUTF8(strings.TrimSpace(strings.ReplaceAll(r.text.String(), "\x00", "")), "")), 800)
	if text == "" {
		return
	}
	r.mu.Lock()
	r.ready = text
	save := r.save
	r.mu.Unlock()
	if save != nil {
		save(text)
	}
}

func (r *ResponseSample) onHit(s *Service, e Event) {
	write := func(text string) {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if _, err := s.pool.Exec(ctx, `UPDATE control_events SET response_excerpt=$1 WHERE id=$2`, text, e.ID); err != nil {
			slog.Warn("control response sample not recorded", "requestId", e.RequestID, "error", err)
		}
	}
	r.mu.Lock()
	text := r.ready
	if text == "" {
		r.save = func(v string) {
			s.background.schedule(len(v), e.RequestID, e.RuleID, func() func() { return func() { write(v) } })
		}
	}
	r.mu.Unlock()
	if text != "" {
		write(text)
	}
}
