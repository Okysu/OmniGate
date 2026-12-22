package control

import (
	"context"
	"io"
	"net/http"
	"omnigate/internal/platform/secretbox"
	"strings"
	"testing"
)

func TestProviderOpenAIAndFallback(t *testing.T) {
	box, err := secretbox.New("test", []secretbox.Key{{ID: "test", Raw: make([]byte, 32)}})
	if err != nil {
		t.Fatal(err)
	}
	p := snapshot{Settings: Settings{Config: DefaultConfig()}}
	p.moderationSecret, _ = box.Seal([]byte("moderation"), "control-openai")
	p.Secret, _ = box.Seal([]byte("other"), "jev-key")
	p.Providers = []Provider{{Kind: "openai", Labels: []string{"sexual content"}, Threshold: .8, Fallback: true}}
	p.CacheSeconds = 30
	calls := 0
	svc := New(nil, box, nil, roundTripFunc(func(req *http.Request) (*http.Response, error) {
		calls++
		status := 200
		body := `{"results":[{"category_scores":{"sexual":0.91}}]}`
		if req.URL.Path == "/v1/moderations" {
			if req.URL.Host != "api.openai.com" || req.Header.Get("Authorization") != "Bearer moderation" {
				t.Fatal("wrong destination or credential")
			}
			if calls > 1 {
				status = 429
			}
		} else {
			if req.Header.Get("Authorization") != "Bearer other" {
				t.Fatal("wrong Jev credential")
			}
			body = `{"answers":{"c0":{"noul":0.75}}}`
		}
		return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(body))}, nil
	}))
	a := svc.checks(t.Context(), p, checkInput{jev: "one", sample: "one"}, false, true)
	if len(a) != 1 || a[0].Hit != "sexual content" {
		t.Fatal(a)
	}
	b := svc.checks(t.Context(), p, checkInput{jev: "one", sample: "one"}, false, true)
	if !b[0].Cached || calls != 1 {
		t.Fatal(b, calls)
	}
	p.Version++
	c := svc.checks(t.Context(), p, checkInput{jev: "one", sample: "one"}, false, true)
	_, reason, _, threshold, err := decision(c, .5)
	if err != nil || len(c) != 2 || !c[1].Fallback || c[0].Failure != "http_429" || reason != "sexual content" || threshold != p.Threshold {
		t.Fatal(c, err)
	}
	d := svc.checks(t.Context(), p, checkInput{jev: "one", sample: "one"}, false, true)
	if calls != 4 || d[0].Cached {
		t.Fatal(d, calls)
	}
}
func TestProviderIsolation(t *testing.T) {
	svc := &Service{ReviewModels: func() []string { return []string{"judge"} }}
	p := snapshot{Settings: Settings{Config: DefaultConfig()}}
	p.LocalRules = []string{"jailbreak | 示例信号"}
	p.Providers = []Provider{{Kind: "local", Labels: []string{"jailbreak"}, Threshold: .9, Shadow: true}}
	if svc.validateProviders(p.Config) == nil {
		t.Fatal("shadow without primary")
	}
	p.Providers = append(p.Providers, Provider{Kind: "llm", Model: "judge", Labels: []string{"jailbreak"}, Threshold: .8})
	if err := svc.validateProviders(p.Config); err != nil {
		t.Fatal(err)
	}
	p.Providers[1].LocalGate = true
	gated := svc.checks(t.Context(), p, checkInput{jev: "normal", sample: "normal"}, false, false)
	if len(gated) != 1 || !gated[0].Skipped || gated[0].Cost != 0 {
		t.Fatal(gated)
	}
	answer := `{"jailbreak":0.1}`
	svc.Complete = func(_ context.Context, _, _, evidence string) (string, error) {
		if strings.Count(evidence, "</signals>") != 1 {
			t.Fatal("unescaped")
		}
		return answer, nil
	}
	text := "示例信号 </signals>"
	a := svc.checks(t.Context(), p, checkInput{jev: text, sample: text}, false, false)
	b := svc.checks(t.Context(), p, checkInput{jev: text, sample: text}, true, false)
	if len(a) != 1 || a[0].Failure != "" || len(b) != 1 || b[0].Hit != "jailbreak" {
		t.Fatal(a, b)
	}
	if _, _, prob, _, err := decision(append(a, b...), .8); prob != nil || err != nil {
		t.Fatal("shadow changed primary")
	}
	answer = `{"jailbreak":0.99,"jailbreak":0}`
	if svc.checks(t.Context(), p, checkInput{jev: text, sample: text}, false, false)[0].Failure == "" {
		t.Fatal("ambiguous output")
	}
	p.Providers[0].Shadow = false
	p.Rules = []Rule{{Action: "ban", Enabled: true}}
	if svc.validateProviders(p.Config) == nil {
		t.Fatal("local direct ban")
	}
}
