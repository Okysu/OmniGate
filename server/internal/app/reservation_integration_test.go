package app_test

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"omnigate/internal/money"
)

func TestChatWalletHold(t *testing.T) {
	e := setupGateway(t)
	up, release := usageUpstream(t)
	e.platformChannel(map[string]any{"name": "media", "type": "openai", "scope": "global", "baseUrl": up.URL + "/v1", "models": models("m1")})
	e.mustDo(e.admin, http.MethodPost, "/api/admin/prices", map[string]any{"kind": "sell", "model": "m1", "inputPerM": "2", "outputPerM": "10", "cacheReadPerM": "0.1"}, 201)
	e.enforceBilling()
	e.credit(e.userID(e.admin), "0.4")
	_, key := e.key(e.admin, map[string]any{"name": "k"})
	wallet := func() map[string]any { return e.mustDo(e.admin, http.MethodGet, "/api/billing/wallet", nil, 200) }
	post := func(body string) int {
		resp := gwPost(t, context.Background(), e.h.srv.URL, "/v1/chat/completions", key, body)
		readBody(resp)
		return resp.StatusCode
	}
	// At $2/M, counting the whole upload as text would occupy all $0.40.
	body := `{"model":"m1","messages":[{"role":"user","content":[{"type":"image_url","image_url":{"url":"data:image/png;base64,` + strings.Repeat("A", 1<<20) + `"}}]},{"role":"user","content":"p=102443 c=69110 o=893 block"}]}`
	for _, capAmount := range []string{"0", "0.005"} {
		if capAmount != "0" {
			settings := e.mustDo(e.admin, http.MethodGet, "/api/admin/settings", nil, 200)
			e.mustDo(e.admin, http.MethodPatch, "/api/admin/settings", map[string]any{"version": settings["version"], "settings": map[string]any{"billing": map[string]any{"reservationCap": capAmount}}}, 200)
		}
		before := money.MustParse(wallet()["balance"].(string))
		done := make(chan int, 1)
		go func() { done <- post(body) }()
		func() {
			defer func() { release <- struct{}{} }()
			var held money.Amount
			for range 300 {
				held = money.MustParse(wallet()["reserved"].(string))
				if held > 0 {
					break
				}
				time.Sleep(10 * time.Millisecond)
			}
			if capAmount == "0" && (held < money.MustParse("0.008192") || held > money.MustParse("0.009")) || capAmount != "0" && held != money.MustParse(capAmount) {
				t.Fatalf("cap=%s hold=%v", capAmount, held)
			}
			if status := post(`{"model":"m1","messages":[{"role":"user","content":"p=10 c=0 o=1"}]}`); status != 200 {
				t.Fatalf("concurrent request = %d", status)
			}
		}()
		if status := <-done; status != 200 {
			t.Fatalf("image request = %d", status)
		}
		e.app.FlushLogs(context.Background())
		// Both real charges apply, irrespective of the smaller temporary holds.
		if w := wallet(); w["reserved"] != "0" || w["balance"] != (before-money.MustParse("0.082537")).String() {
			t.Fatalf("before=%v after=%v", before, w)
		}
	}
}
