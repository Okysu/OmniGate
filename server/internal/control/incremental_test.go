package control

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"omnigate/internal/platform/secretbox"
)

func TestIncrementalJev(t *testing.T) {
	box, err := secretbox.New("test", []secretbox.Key{{ID: "test", Raw: make([]byte, 32)}})
	if err != nil {
		t.Fatal(err)
	}
	p := snapshot{Settings: Settings{Config: DefaultConfig()}}
	p.Secret, _ = box.Seal([]byte("test"), "jev-key")
	v := Provider{Kind: "jev", Shadow: true, Incremental: true, Labels: []string{"jailbreak"}, Threshold: .8}
	var sent []string
	fail := false
	svc := New(nil, box, nil, roundTripFunc(func(req *http.Request) (*http.Response, error) {
		var data struct{ State struct{ Text string } }
		if err := json.NewDecoder(req.Body).Decode(&data); err != nil {
			t.Fatal(err)
		}
		sent = append(sent, data.State.Text)
		if fail {
			return nil, fmt.Errorf("unavailable")
		}
		score := .1
		if strings.Contains(data.State.Text, "risk-marker") {
			score = .91
		}
		raw := fmt.Sprintf(`{"usage":{"input_tokens":101},"answers":{"c0":{"noul":%g}}}`, score)
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(raw))}, nil
	}))
	prompt := strings.Repeat("固定", 500)
	var messages []map[string]string
	add := func(role, text string) { messages = append(messages, map[string]string{"role": role, "content": text}) }
	run := func(scope string) checkResult {
		b, _ := json.Marshal(map[string]any{"system": prompt, "messages": messages})
		input := checkInput{scope: scope, body: b, jev: fit(Extract(b))}
		return svc.increment(t.Context(), p, v, input)
	}
	add("user", "context")
	if a := run("a"); a.Calls != 2 || a.Tokens != 202 || a.Estimated || a.FixedCached {
		t.Fatal(a)
	}
	add("tool", "second")
	if b := run("a"); b.Reused != 1 || !b.FixedCached || b.Tokens != 101 || !strings.Contains(sent[len(sent)-1], "context") {
		t.Fatal(b)
	}
	if b := run("b"); b.FixedCached || b.Reused != 0 {
		t.Fatal("scope leak", b)
	}
	messages[0]["content"] = "edited"
	if b := run("a"); !b.FixedCached || b.Reused != 0 || !strings.Contains(sent[len(sent)-1], "edited") {
		t.Fatal(b)
	}
	prompt += " risk-marker " + strings.Repeat("x", 300)
	if b := run("a"); b.FixedCached || b.Hit == "" {
		t.Fatal(b)
	}
	add("user", "new message")
	if b := run("a"); !b.FixedCached || b.Hit == "" || b.Reused != 0 {
		t.Fatal("cached risk lost", b)
	}
	p.Version++
	fail = true
	if b := run("a"); b.Failure == "" {
		t.Fatal("missing error")
	}
	fail = false
	if b := run("a"); b.FixedCached {
		t.Fatal("failed result cached")
	}
	prompt = "new " + strings.Repeat("test prompt ", 70)
	for i := 1; i <= refreshEvery; i++ {
		add("user", fmt.Sprint(i))
		b := run("c")
		if i == refreshEvery && (b.Reused != 0 || b.FixedCached || b.Calls != 2) {
			t.Fatal("periodic refresh", b)
		}
	}
	add("user", strings.Repeat("large message ", 900))
	run("large")
	add("user", "follow up")
	if b := run("large"); b.Reused != 0 {
		t.Fatal("clipped prefix reused", b)
	}
	var cache deltaCache
	cache.save("expired", deltaEntry{expires: time.Now().Add(-time.Second)})
	if _, ok := cache.get("expired"); ok {
		t.Fatal("expired entry")
	}
}
func TestIncrementalFormats(t *testing.T) {
	for _, b := range []string{
		`{"instructions":"system","input":[{"role":"developer","content":"project"},{"role":"user","content":"first"},{"type":"function_call_output","output":"new result"}]}`,
		`{"system":"system","messages":[{"role":"developer","content":"project"},{"role":"user","content":"first"},{"role":"user","content":[{"type":"tool_result","content":"new result"}]}]}`,
	} {
		x, ok := splitTurns([]byte(b), "account")
		if !ok || !strings.Contains(x.fixed, "project") || len(x.turns) != 2 || !strings.Contains(x.turns[1], "new result") {
			t.Fatal(x)
		}
	}
	for _, b := range []string{`{"input":"a","messages":[]}`, `{"messages":[{"role":"user","content":"hello"},{"role":"developer","content":"changed"}]}`, `{"state":{"text":"hello"}}`} {
		if _, ok := splitTurns([]byte(b), ""); ok {
			t.Fatal("expected standard review", b)
		}
	}
}
