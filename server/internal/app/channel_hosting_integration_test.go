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
	if err := svc.CreditHosting(context.Background(), entry["requestId"].(string), uuid.MustParse(channelID), uuid.MustParse(hostID), 1500, false, nil); err != nil {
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
	free := e.newGroup(map[string]any{"name": "Hosting VIP", "priceMultiplier": "0"})
	e.moveUser(e.userID(e.carol), free)
	status, _, raw = readBody(gwPost(t, context.Background(), base, "/v1/chat/completions", key, chat("m1")))
	if status != 200 {
		t.Fatalf("VIP request = %d: %s", status, raw)
	}
	entry = e.lastLog(e.carol, "")
	if entry["priceMultiplier"] != "0" || entry["quotaCharge"] != "0" || wallet() != "0.0054" {
		t.Fatalf("VIP settlement: entry=%v host balance=%v", entry, wallet())
	}
	// Reconstruct a partially paid legacy request and verify that retries
	// cannot credit its difference twice.
	if _, err := e.pool.Exec(context.Background(), "UPDATE ledger_entries SET amount_nano=900000,balance_after_nano=4500000 WHERE ref_id=$1 AND kind='adjust'", entry["requestId"]); err != nil {
		t.Fatal(err)
	}
	if _, err := e.pool.Exec(context.Background(), "UPDATE wallets SET balance_nano=4500000 WHERE user_id=$1", uuid.MustParse(hostID)); err != nil {
		t.Fatal(err)
	}
	startedAt, err := time.Parse(time.RFC3339Nano, entry["startedAt"].(string))
	if err != nil {
		t.Fatal(err)
	}
	backfillPath := "/api/admin/billing/hosting/" + channelID + "/backfill"
	window := map[string]any{"from": startedAt.Add(-time.Microsecond), "to": time.Now().UTC()}
	preview := e.mustDo(e.admin, http.MethodPost, backfillPath+"?dryRun=true", window, 200)
	if preview["amount"] != "0.0009" || wallet() != "0.0045" {
		t.Fatalf("backfill preview=%v balance=%v", preview, wallet())
	}
	result := e.mustDo(e.admin, http.MethodPost, backfillPath, window, 200)
	repeated := e.mustDo(e.admin, http.MethodPost, backfillPath, window, 200)
	if result["amount"] != "0.0009" || repeated["amount"] != "0" || wallet() != "0.0054" {
		t.Fatalf("backfill result=%v repeated=%v balance=%v", result, repeated, wallet())
	}
	publish(getHosting()["version"], []string{}, 204)
	waitModels(false)
	publish(getHosting()["version"], []string{"account/m1"}, 204)
	waitModels(true)
	e.mustDo(host, http.MethodPost, "/api/channel-shares/"+channelID+"/leave", nil, 204)
	waitModels(false)
}
