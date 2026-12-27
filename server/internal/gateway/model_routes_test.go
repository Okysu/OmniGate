package gateway

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
	"omnigate/internal/affinity"
	"omnigate/internal/keys"
	"omnigate/internal/protocol"
	"omnigate/internal/routing"
)

func TestModelRouteSessionBoundaries(t *testing.T) {
	modelSession := func(r *http.Request, st *reqState, cfg routing.ModelRoute) ([32]byte, bool) {
		var c modelChoice
		new(Gateway).bindModelSession(r, st, cfg, &c)
		return c.key, c.pinned
	}
	r := httptest.NewRequest("POST", "/v1/chat/completions", nil)
	st := &reqState{dialect: protocol.OpenAIChat, auth: &keys.Auth{UserID: uuid.New(), Key: &keys.Key{ID: uuid.New()}}}
	cfg := routing.ModelRoute{Alias: "auto", Mode: "sticky", Primary: "base", Advanced: "pro", Tools: true}
	if _, ok := modelSession(r, st, cfg); ok {
		t.Error("missing session was bound")
	}
	r.Header.Set("X-OmniGate-Session", "session")
	orig, ok := modelSession(r, st, cfg)
	if !ok {
		t.Fatal("no explicit binding")
	}
	cfg.Description = "changed"
	if h, _ := modelSession(r, st, cfg); h != orig {
		t.Error("cosmetic change broke affinity")
	}
	for _, field := range []string{"user", "key", "alias", "target", "session", "dialect", "strategy"} {
		reset := cfg
		req := r.Clone(r.Context())
		other := reqState{dialect: st.dialect}
		owner := *st.auth
		other.auth = &owner
		switch field {
		case "user":
			owner.UserID = uuid.New()
		case "key":
			owner.Key = &keys.Key{ID: uuid.New()}
		case "alias":
			reset.Alias = "another"
		case "target":
			reset.Advanced = "another"
		case "session":
			req.Header.Set("X-OmniGate-Session", "next")
		case "dialect":
			other.dialect = protocol.Anthropic
		case "strategy":
			reset.Tools = false
		}
		if h, ok := modelSession(req, &other, reset); !ok || h == orig {
			t.Errorf("%s failed to isolate", field)
		}
	}
}

func TestModelRouteStickyRacesAndExpiration(t *testing.T) {
	now := time.Now()
	g := &Gateway{modelPins: affinity.NewStore(func() time.Time { return now })}
	base, pro := modelIdentity("base"), modelIdentity("pro")
	for i, mode := range []string{"sticky", "upgrade"} {
		a := modelChoice{mode: mode, selected: base, pinned: true, key: [32]byte{byte(i)}}
		b := a
		b.selected, b.advanced = pro, true
		g.commitModelChoice(&a)
		g.commitModelChoice(&b)
		want := base
		if mode == "upgrade" {
			want = pro
		}
		g.commitModelChoice(&a)
		if got, _ := g.modelPins.Get(a.key); got != want {
			t.Fatalf("out-of-order %s commit = %s", mode, got)
		}
		now = now.Add(31 * time.Minute)
		if _, ok := g.modelPins.Get(a.key); ok {
			t.Fatal("expired binding survived")
		}
	}
}

func TestAgentRouteSessionSignals(t *testing.T) {
	g := &Gateway{modelPins: affinity.NewStore(nil)}
	req := httptest.NewRequest("POST", "/v1/responses", nil)
	owner := &keys.Auth{UserID: uuid.New(), Key: &keys.Key{ID: uuid.New()}}
	cfg := routing.ModelRoute{Alias: "auto", Mode: "sticky", Primary: "a", Advanced: "b", Tools: true}
	bind := func(dialect, body, source string) *reqState {
		t.Helper()
		st := &reqState{dialect: dialect, body: []byte(body), auth: owner, choice: &modelChoice{mode: "sticky", selected: modelIdentity("b")}}
		if got := g.bindModelSession(req, st, cfg, st.choice); got != source {
			t.Fatalf("session = %s, want %s", got, source)
		}
		if st.choice.pinned {
			st.choice.previous, _ = g.modelPins.Get(st.choice.key)
		}
		return st
	}
	for _, tc := range []struct{ dialect, first, next, src string }{
		{protocol.OpenAIResponses, `{"prompt_cache_key":"codex","input":"ask"}`, `{"prompt_cache_key":"codex","input":"more"}`, "prompt-cache-key"},
		{protocol.OpenAIResponses, `{"conversation":"conv1"}`, `{"conversation":{"id":"conv1"},"input":"more"}`, "conversation"},
		{protocol.Anthropic, `{"metadata":{"user_id":"user_123_session_abc"}}`, `{"metadata":{"user_id":"{\"session_id\":\"abc\"}"}}`, "claude"},
		{protocol.OpenAIChat, `{"metadata":{"thread_id":"thread"}}`, `{"metadata":{"thread_id":"thread"},"messages":[]}`, "metadata"},
		{protocol.OpenAIChat, `{"messages":[{"role":"user","content":"hello"}]}`, `{"messages":[{"role":"user","content":"hello"},{"role":"assistant","content":"hi"},{"role":"user","content":"more"}]}`, "history"},
	} {
		if bind(tc.dialect, tc.first, tc.src).choice.key != bind(tc.dialect, tc.next, tc.src).choice.key {
			t.Errorf("lost %s", tc.src)
		}
	}
	bind(protocol.Anthropic, `{"metadata":{"user_id":"static_user"}}`, "none")
	a := bind(protocol.OpenAIResponses, `{"input":"first"}`, "history")
	b := bind(protocol.OpenAIResponses, `{"input":"different"}`, "history")
	if a.choice.key == b.choice.key {
		t.Fatal("unrelated conversations aliased")
	}
	a.noteRouteResponse([]byte(`{"id":"resp_1"}`), false)
	bind(protocol.OpenAIResponses, `{"previous_response_id":"resp_1"}`, "none")
	g.commitModelChoice(a.choice)
	next := bind(protocol.OpenAIResponses, `{"previous_response_id":"resp_1","input":"next"}`, "response-chain")
	if next.choice.key != a.choice.key {
		t.Fatal("lost unary response chain")
	}
	next.noteRouteResponse([]byte("event: response.created\ndata: {\"response\":{\"id\":\"resp_2\"}}\n\n"), true)
	g.commitModelChoice(next.choice)
	if bind(protocol.OpenAIResponses, `{"previous_response_id":"resp_2"}`, "response-chain").choice.key != a.choice.key {
		t.Fatal("lost streamed response chain")
	}
	owner.Key = &keys.Key{ID: uuid.New()}
	bind(protocol.OpenAIResponses, `{"previous_response_id":"resp_2"}`, "none")
}

func TestModelRouteTriggers(t *testing.T) {
	cfg := routing.ModelRoute{Primary: "base", Advanced: "pro", Mode: "upgrade", HighReasoning: true, Tools: true, ThresholdKiB: 1}
	for _, c := range []struct{ body, effort, reason string }{
		{"{}", "xhigh", "reasoning"}, {`{"tools":[{"type":"function"}]}`, "", "tools"},
		{`{"tools":[{"name":"read"}]}`, "", "tools"}, {string(make([]byte, 1024)), "", "size"},
		{`{"tools":[]}`, "low", "session"}, {string(make([]byte, 1023)), "", "session"},
	} {
		got, reason := chooseModel(cfg, []byte(c.body), c.effort, modelIdentity("base"))
		if reason != c.reason || (got == "base") != (c.reason == "session") {
			t.Errorf("got %s %s for %s", got, reason, c.reason)
		}
	}
	// Synthetic long dialogue with alternating tool declarations. This
	// measures switches only, not actual provider cache hits.
	for mode, want := range map[string]int{"sticky": 0, "priority": 0, "upgrade": 1, "dynamic": 9} {
		cfg.Mode = mode
		prev := uuid.Nil
		changed := 0
		for i := range 10 {
			body := []byte("{}")
			if i%2 != 0 {
				body = []byte(`{"tools":[{"type":"function"}]}`)
			}
			m, _ := chooseModel(cfg, body, "", prev)
			if i > 0 && modelIdentity(m) != prev {
				changed++
			}
			prev = modelIdentity(m)
		}
		if changed != want {
			t.Errorf("%s switched %d times, want %d", mode, changed, want)
		}
	}
}
