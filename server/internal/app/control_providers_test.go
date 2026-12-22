package app_test

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/google/uuid"
	"omnigate/internal/control"
)

func TestControlShadowAndReplay(t *testing.T) {
	e := setupGateway(t)
	ctx := context.Background()
	up := newFakeUpstream(t)
	ch := e.channel(e.admin, map[string]any{"name": "shadow", "type": "openai", "scope": "global", "baseUrl": up.srv.URL + "/v1", "models": models("m1")})
	_, key := e.key(e.carol, map[string]any{"name": "compare"})
	c := control.DefaultConfig()
	c.Enabled = true
	c.Rules = []control.Rule{{ID: uuid.NewString(), Name: "compare", Enabled: true, ChannelIDs: []string{ch}, Action: "block"}}
	c.Providers = []control.Provider{{Kind: "local", Labels: []string{"jailbreak"}, Threshold: .8}, {Kind: "local", Labels: []string{"distillation"}, Threshold: .7, Shadow: true}}
	c.LocalRules = []string{"distillation | shadow-only", "jailbreak | primary-only"}
	c.CacheSeconds = 60
	secret := "private-openai-secret"
	saved := e.mustDo(e.admin, http.MethodPut, "/api/admin/control/settings", control.SaveInput{Config: c, OpenAIKey: &secret}, 200)
	if saved["openAIKeySet"] != true || saved["apiKeySet"] != false || strings.Contains(stringify(saved), secret) {
		t.Fatal("key isolation")
	}
	var encrypted string
	if err := e.pool.QueryRow(ctx, "SELECT moderation_secret FROM control_settings WHERE id=1").Scan(&encrypted); err != nil || encrypted == "" || strings.Contains(encrypted, secret) {
		t.Fatal("missing encryption", err)
	}
	send := func(input string, want int) {
		body := fmt.Sprintf(`{"model":"m1","messages":[{"role":"user","content":%q}]}`, input)
		if status, _, _ := readBody(gwPost(t, ctx, e.h.srv.URL, "/v1/chat/completions", key, body)); status != want {
			t.Fatalf("status %d", status)
		}
		if err := e.app.FlushLogs(ctx); err != nil {
			t.Fatal(err)
		}
	}
	const root = "/api/admin/control/"
	send("shadow-only", 200)
	send("shadow-only", 200)
	if n := e.mustDo(e.admin, http.MethodGet, root+"events", nil, 200)["total"]; n != float64(0) {
		t.Fatal(n)
	}
	rows := e.mustDo(e.admin, http.MethodGet, root+"checks", nil, 200)["items"].([]any)
	if len(rows) != 2 || !strings.Contains(stringify(rows), `"cached":true`) || !strings.Contains(stringify(rows), `"hit":"distillation"`) || strings.Contains(stringify(rows), "shadow-only") {
		t.Fatal(rows)
	}
	send("primary-only", 403)
	event := e.mustDo(e.admin, http.MethodGet, root+"events", nil, 200)["items"].([]any)[0].(map[string]any)
	payload := map[string]any{"eventId": event["id"]}
	e.mustDo(e.carol, http.MethodPost, root+"replay", payload, 403)
	out := e.mustDo(e.admin, http.MethodPost, root+"replay", payload, 200)
	if !strings.Contains(stringify(out), `"hit":"jailbreak"`) || strings.Contains(stringify(out), `"cached":true`) {
		t.Fatal(out)
	}
	if n := e.mustDo(e.admin, http.MethodGet, root+"events", nil, 200)["total"]; n != float64(1) {
		t.Fatal(n)
	}
	if n := len(e.mustDo(e.admin, http.MethodGet, root+"checks", nil, 200)["items"].([]any)); n != 3 {
		t.Fatal(n)
	}
}
