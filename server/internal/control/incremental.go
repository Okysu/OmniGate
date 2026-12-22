package control

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"omnigate/internal/protocol"
)

// The estimate includes the questions and request envelope; never present it as billing data.
func (r *checkResult) meter(raw, body []byte) {
	var usage struct {
		Usage struct {
			Input int64 `json:"input_tokens"`
		} `json:"usage"`
	}
	if json.Unmarshal(body, &usage) == nil && usage.Usage.Input > 0 {
		r.Tokens = usage.Usage.Input
	} else {
		r.Tokens = protocol.EstimateTokens(len(raw))
		r.Estimated = true
	}
}

func pairID(v Provider) string {
	labels := slices.Clone(v.Labels)
	slices.Sort(labels)
	key, _ := json.Marshal([]any{labels, v.Threshold, v.LocalGate})
	return digest(key)[:16]
}

const refreshEvery = 16

type deltaEntry struct {
	result  checkResult
	depth   int
	expires time.Time
}
type deltaCache struct {
	mu      sync.Mutex
	entries map[string]deltaEntry
}

func (c *deltaCache) get(k string) (deltaEntry, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	v, ok := c.entries[k]
	return v, ok && time.Now().Before(v.expires)
}
func (c *deltaCache) save(k string, v deltaEntry) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.entries == nil || len(c.entries) >= 4096 {
		c.entries = map[string]deltaEntry{}
	}
	c.entries[k] = v
}

// Only reuse a verified sequence of complete messages, never a common visible
// prefix of truncated text. Keep hashes, scores and expiry, not the messages.
type deltaParts struct {
	fixed    string
	key      string
	turns    []string
	prefixes []string
}

func splitTurns(body []byte, scope string) (deltaParts, bool) {
	var root map[string]any
	if json.Unmarshal(body, &root) != nil {
		return deltaParts{}, false
	}
	for _, k := range []string{"prompt", "query", "suffix", "documents", "state"} {
		if root[k] != nil {
			return deltaParts{}, false
		}
	}
	if root["messages"] != nil && root["input"] != nil {
		return deltaParts{}, false
	}
	raw := root["messages"]
	if raw == nil {
		raw = root["input"]
	}
	if str, ok := raw.(string); ok {
		raw = []any{map[string]any{"role": "user", "content": str}}
	}
	messages, ok := raw.([]any)
	if !ok || len(messages) == 0 || len(messages) > 4096 {
		return deltaParts{}, false
	}
	fixed := map[string]any{"system": root["system"], "instructions": root["instructions"]}
	// Only send tool names and descriptions, never schemas or binary arguments.
	if tools, ok := root["tools"].([]any); ok {
		var desc []string
		for _, item := range tools {
			tool, _ := item.(map[string]any)
			if fn, ok := tool["function"].(map[string]any); ok {
				tool = fn
			}
			for _, k := range []string{"name", "description"} {
				if s, ok := tool[k].(string); ok && s != "" {
					desc = append(desc, s)
				}
			}
		}
		if len(desc) > 0 {
			fixed["query"] = "tools: " + strings.Join(desc, "\n")
		}
	}
	n := 0
	for _, m := range messages {
		msg, _ := m.(map[string]any)
		if msg["role"] != "system" && msg["role"] != "developer" {
			break
		}
		n++
	}
	if n == len(messages) {
		return deltaParts{}, false
	}
	fixed["messages"] = messages[:n]
	b, _ := json.Marshal([]any{scope, fixed, root["tools"]})
	parts := deltaParts{key: digest(b), fixed: protocol.Redact(extractFields(fixed))}
	chain := parts.key
	for _, m := range messages[n:] {
		msg, ok := m.(map[string]any)
		if !ok || msg["role"] == "developer" || msg["role"] == "system" {
			return deltaParts{}, false
		}
		t := extractFields(map[string]any{"input": []any{m}})
		if kind, _ := msg["type"].(string); kind != "" && msg["role"] == nil {
			t = kind + ": " + t
		}
		b, _ := json.Marshal(msg)
		chain = digest(append([]byte(chain), b...))
		parts.turns = append(parts.turns, t)
		parts.prefixes = append(parts.prefixes, chain)
	}
	return parts, true
}

func combineChecks(main, other checkResult) checkResult {
	main.Calls += other.Calls
	main.Tokens += other.Tokens
	main.Estimated = main.Estimated || other.Estimated
	main.Cost += other.Cost
	main.Millis += other.Millis
	if other.Failure != "" {
		main.Failure = other.Failure
	}
	if main.Failure != "" {
		main.Hit = ""
		main.Probability = nil
		return main
	}
	main.Scores = slices.Clone(main.Scores)
	for i, score := range other.Scores {
		if i < len(main.Scores) && score.Probability > main.Scores[i].Probability {
			main.Scores[i] = score
		}
	}
	if other.Probability != nil && (main.Probability == nil || *other.Probability > *main.Probability) {
		main.Probability = other.Probability
		main.Hit = other.Hit
	}
	return main
}

func (s *Service) increment(ctx context.Context, p snapshot, v Provider, input checkInput) checkResult {
	run := func(text string) checkResult { return s.runProvider(ctx, p, v, text, false) }
	if len(input.body) == 0 {
		return run(input.jev)
	}
	scope := fmt.Sprintf("%s/%d/%s/%s/%t", input.scope, p.Version, p.Model, pairID(v), v.Shadow)
	parts, ok := splitTurns(input.body, scope)
	if !ok {
		return run(input.jev)
	}
	cache := &s.deltas
	if input.replayCache != nil {
		cache = input.replayCache
	}
	ttl := p.CacheSeconds
	if ttl <= 0 {
		ttl = 300
	}
	expires := time.Now().Add(time.Duration(ttl) * time.Second)
	// Never skip the latest message, even on an exact retry.
	skip, depth := 0, 0
	for i := len(parts.turns) - 2; i >= 0; i-- {
		if prev, ok := cache.get(parts.prefixes[i]); ok {
			skip, depth = i+1, prev.depth
			break
		}
	}
	verified := skip
	refresh := depth >= refreshEvery-1
	if refresh {
		skip, depth = 0, 0
	}
	var fixed checkResult
	cached := false
	separate := utf8.RuneCountInString(parts.fixed) > 400
	if separate {
		entry, found := cache.get(parts.key)
		if found && !refresh {
			fixed = entry.result
			fixed.Millis = 0
			fixed.Cost = 0
			fixed.Calls = 0
			fixed.Tokens = 0
			fixed.Estimated = false
			cached = true
		} else {
			// Long directives can contain risk signals outside the standard head/tail clip.
			text := fit(parts.fixed)
			if len([]rune(parts.fixed)) > 8000 {
				fragment := instructionExcerpt([]instructionSource{{"system", parts.fixed}}, 1600)
				if fragment != "" {
					text = fragment + "\n" + ends(text, 6300)
				}
			}
			fixed = run(text)
			if fixed.Failure != "" {
				return fixed
			}
			cache.save(parts.key, deltaEntry{result: fixed, expires: expires})
		}
	}
	text := input.jev
	if !refresh && (skip > 0 || separate) {
		anchor := parts.fixed
		if separate {
			anchor = ends(anchor, 220)
		}
		var contextText string
		if skip > 0 {
			contextText = ends(strings.Join(parts.turns[max(0, skip-4):skip], "\n"), 600)
			for j := skip - 1; j >= 0; j-- {
				if strings.HasPrefix(parts.turns[j], "user: ") {
					if !strings.Contains(contextText, parts.turns[j]) {
						contextText = ends(parts.turns[j], 400) + "\n" + contextText
					}
					break
				}
			}
		}
		delta := strings.Join(parts.turns[skip:], "\n")
		text = fit(strings.TrimSpace(anchor + "\n" + contextText + "\n" + delta))
	}
	r := run(text)
	if separate {
		r = combineChecks(r, fixed)
	}
	r.FixedCached = cached
	r.Reused = skip
	// Do not forget a prior hit by treating the prefix as clean.
	covered := !strings.Contains(text, "\n[truncated]\n")
	if !covered && refresh && verified > 0 {
		// The middle of a refresh may be clipped. Only extend a previously
		// checked prefix if all new turns survived intact in the tail.
		tail := strings.Join(parts.turns[verified:], "\n")
		covered = tail != "" && strings.HasSuffix(text, tail) && utf8.RuneCountInString(tail) <= 5900
	}
	if r.Failure == "" && r.Hit == "" && covered {
		cache.save(parts.prefixes[len(parts.prefixes)-1], deltaEntry{depth: depth + 1, expires: expires})
	}
	return r
}
