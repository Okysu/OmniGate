package app_test

import (
	"context"
	"log/slog"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"omnigate/internal/billing"
)

func TestChannelHosting(t *testing.T) {
	e, host := setupTiers(t)
	up := newModelUpstream(t, 0)
	hostID := e.userID(host)
	channelID := e.channel(e.admin, map[string]any{
		"name": "Hosted", "type": "openai", "baseUrl": pub(up.srv.URL) + "/v1",
		"scope": "shared", "sharedWith": []string{hostID},
		"models": []map[string]any{
			{"model": "account/m1", "upstreamModel": "account/up-m1"},
			{"model": "account/m2", "upstreamModel": "account/up-m2"},
		},
	})
	path := "/api/channels/" + channelID + "/hosting"
	config := map[string]any{"userId": hostID, "prefix": "account", "shareBps": 1500}
	e.mustDo(host, http.MethodPut, path, config, 403)
	e.mustDo(e.admin, http.MethodPut, path, config, 204)
	getHosting := func() map[string]any {
		return e.mustDo(host, http.MethodGet, path, nil, 200)["hosting"].(map[string]any)
	}
	e.mustDo(e.carol, http.MethodGet, path, nil, 404)
	publish := func(version any, models []string, status int) {
		e.mustDo(host, http.MethodPut, path+"/publication", map[string]any{"version": version, "publicModels": models}, status)
	}
	cfg := getHosting()
	publish(cfg["version"], []string{"account/m1"}, 422)
	e.acceptShare(host, channelID)
	_, key := e.key(e.carol, map[string]any{"name": "caller"})
	base := e.h.srv.URL
	if slices.Contains(v1Models(t, base, key), "m1") {
		t.Fatal("alias published before consent")
	}
	publish(cfg["version"], []string{"account/m1"}, 204)
	publish(cfg["version"], []string{"account/m2"}, 409)
	waitModels := func(public bool) {
		t.Helper()
		for range 50 {
			got := v1Models(t, base, key)
			if slices.Contains(got, "account/m1") || slices.Contains(got, "m2") {
				t.Fatalf("unpublished models visible: %v", got)
			}
			if slices.Contains(got, "m1") == public {
				return
			}
			time.Sleep(20 * time.Millisecond)
		}
		t.Fatalf("alias presence did not become %v", public)
	}
	waitModels(true)
	e.mustDo(e.admin, http.MethodPost, "/api/admin/prices", map[string]any{
		"kind": "sell", "model": "m1", "inputPerM": "1000", "outputPerM": "1000",
	}, 201)
	e.enforceBilling()
	e.credit(e.userID(e.carol), "1")
	status, _, raw := readBody(gwPost(t, context.Background(), base, "/v1/chat/completions", key, chat("m1")))
	if status != 200 || up.lastModel() != "account/up-m1" {
		t.Fatalf("route = %d, upstream model %q: %s", status, up.lastModel(), raw)
	}
	entry := e.lastLog(e.carol, "")
	if entry["charge"] != "0.012" {
		t.Fatalf("charge = %v", entry["charge"])
	}
	wallet := func() any {
		return e.mustDo(host, http.MethodGet, "/api/billing/wallet", nil, 200)["balance"]
	}
	if balance := wallet(); balance != "0.0018" {
		t.Fatalf("host balance %v", balance)
	}
	svc := billing.NewService(e.pool, nil, slog.Default())
	if err := svc.CreditHosting(context.Background(), entry["requestId"].(string), uuid.MustParse(channelID), uuid.MustParse(hostID), 1500, false); err != nil {
		t.Fatal(err)
	}
	if balance := wallet(); balance != "0.0018" {
		t.Fatalf("duplicate payout: %v", balance)
	}

	plan := e.mustDo(e.admin, http.MethodPost, "/api/admin/billing/plans", map[string]any{
		"name": "Hosting test", "description": "", "duration": "30d", "models": []string{"m1"},
		"rules": []map[string]any{{"id": "total", "label": "Total", "meter": "charge",
			"window": map[string]any{"kind": "lifetime"}, "limit": "1"}},
	}, 201)
	e.mustDo(e.admin, http.MethodPost, "/api/admin/billing/subscriptions", map[string]any{
		"userId": e.userID(e.carol), "planId": plan["id"], "periods": 1,
	}, 201)
	status, _, raw = readBody(gwPost(t, context.Background(), base, "/v1/chat/completions", key, chat("m1")))
	if status != 200 {
		t.Fatalf("plan request = %d: %s", status, raw)
	}
	entry = e.lastLog(e.carol, "")
	if entry["quotaCharge"] != "0.012" || entry["charge"] != "0" || wallet() != "0.0036" {
		t.Fatalf("plan settlement: charge=%v quota=%v host balance=%v", entry["charge"], entry["quotaCharge"], wallet())
	}
	publish(getHosting()["version"], []string{}, 204)
	waitModels(false)
	publish(getHosting()["version"], []string{"account/m1"}, 204)
	waitModels(true)
	e.mustDo(host, http.MethodPost, "/api/channel-shares/"+channelID+"/leave", nil, 204)
	waitModels(false)
}
