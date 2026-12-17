package app_test

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"omnigate/internal/control"
	"omnigate/internal/gateway"
)

func TestEdgeExecution(t *testing.T) {
	e := setupLimits(t)
	fake := newFakeUpstream(t)
	var drop atomic.Bool
	var upgrades atomic.Int32
	var last atomic.Pointer[net.Conn]
	tls := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if drop.Swap(false) {
			_ = (*last.Load()).Close()
		}
		fake.serve(w, r)
	}))
	defer tls.Close()
	id := e.channel(e.admin, map[string]any{"name": "sh", "type": "openai", "baseUrl": tls.URL + "/v1", "scope": "global", "models": models("local")})
	e.mustDo(e.admin, "POST", "/api/admin/prices", map[string]any{"model": "local", "kind": "sell", "inputPerM": "1000", "outputPerM": "1000"}, 201)
	secret := strings.Repeat("s", 32)

	master := httptest.NewUnstartedServer(e.app.Handler())
	master.Config.ConnState = func(c net.Conn, state http.ConnState) {
		if state == http.StateHijacked {
			upgrades.Add(1)
			last.Store(&c)
		}
	}
	master.StartTLS()
	defer master.Close()
	const path = "/api/admin/edges"
	e.mustDo(e.bob, "GET", path, nil, 403)
	cfgNode := map[string]any{"id": "sh", "secret": secret, "channelIds": []string{id}, "enabled": true, "baseUrl": "https://127.0.0.1:48111/v1", "version": 0}
	cfgNode["transport"] = "quic"
	e.mustDo(e.admin, "POST", path, cfgNode, 422)
	cfgNode["udpPort"] = 65536
	e.mustDo(e.admin, "POST", path, cfgNode, 422)
	cfgNode["udpPort"] = 4433
	cfgNode["transport"] = "unknown"
	e.mustDo(e.admin, "POST", path, cfgNode, 422)
	cfgNode["transport"] = "auto"
	e.mustDo(e.admin, "POST", path, cfgNode, 200)
	list := e.mustDo(e.admin, "GET", path, nil, 200)
	node := list["items"].([]any)[0].(map[string]any)
	if node["transport"] != "auto" || node["udpPort"] != float64(4433) {
		t.Fatal("transport was not persisted")
	}
	raw, _ := json.Marshal(list)
	if bytes.Contains(raw, []byte(secret)) || len(list["items"].([]any)) != 1 {
		t.Fatal("node missing or secret exposed")
	}
	var stored []byte
	if err := e.pool.QueryRow(t.Context(), "SELECT value FROM system_settings WHERE key='edge.nodes.v1'").Scan(&stored); err != nil || bytes.Contains(stored, []byte(secret)) {
		t.Fatalf("encrypted settings: %v", err)
	}
	delete(cfgNode, "secret")
	e.mustDo(e.admin, "PUT", path+"/sh", cfgNode, 409)
	cfgNode["version"] = 1
	cfgNode["enabled"] = false
	e.mustDo(e.admin, "PUT", path+"/sh", cfgNode, 200)
	transport := tls.Client().Transport.(*http.Transport).Clone()
	transport.DialContext = loopback.DialContext
	defer transport.CloseIdleConnections()
	handler, err := gateway.NewEdgeHandler(master.URL, "sh", secret, master.Client().Transport, transport)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := handler.StartOutbox(t.Context(), dir); err != nil {
		t.Fatal(err)
	}
	edge := httptest.NewServer(handler)
	defer edge.Close()
	call := func(key, body string, want int, contains string) {
		t.Helper()
		status, _, raw := readBody(gwPost(t, context.Background(), edge.URL, "/v1/chat/completions", key, body))
		if status != want || !strings.Contains(raw, contains) {
			t.Fatalf("status %d body %s", status, raw)
		}
	}
	call(e.ck, chat("local"), 502, "")
	cfgNode["version"] = 2
	cfgNode["enabled"] = true
	e.mustDo(e.admin, "PUT", path+"/sh", cfgNode, 200)
	bad, err := gateway.NewEdgeHandler(master.URL, "sh", strings.Repeat("z", 32), master.Client().Transport, tls.Client().Transport)
	if err != nil {
		t.Fatal(err)
	}
	unauthorized := httptest.NewServer(bad)
	defer unauthorized.Close()
	status, _, _ := readBody(gwPost(t, context.Background(), unauthorized.URL, "/v1/chat/completions", e.ck, chat("local")))
	if status != 502 {
		t.Fatalf("untrusted edge got %d", status)
	}
	call("sk-invalid", chat("local"), 401, "error")
	if fake.hits.Load() != 0 {
		t.Fatal("unauthenticated execution")
	}
	call(e.ck, chat("local"), 200, "hello")
	call(e.ck, `{"model":"local","stream":true,"messages":[{"role":"user","content":"hello"}]}`, 200, "[DONE]")
	if fake.hits.Load() != 2 {
		t.Fatal("expected two local executions")
	}
	log := e.lastLog(e.admin, "model=local")
	attempt := log["fallbackPath"].([]any)[0].(map[string]any)
	if attempt["entryNode"] != "sh" || attempt["executionNode"] != "sh" {
		t.Fatalf("nodes: %v", attempt)
	}
	summary := e.mustDo(e.admin, "GET", "/api/stats/summary?entryNode=sh&executionNode=sh&model=local", nil, 200)
	nodes := summary["byNode"].([]any)
	if len(nodes) != 1 || nodes[0].(map[string]any)["requests"] != float64(2) {
		t.Fatal(nodes)
	}
	timing := log["timing"].(map[string]any)
	for _, k := range []string{"uploadMs", "parseMs", "acquireMs", "dispatchMs", "authMs", "routeMs", "admissionMs", "convertMs", "connectMs"} {
		if timing[k] == nil {
			t.Fatalf("missing %s: %v", k, timing)
		}
	}
	var balance, reserved int64
	if err := e.pool.QueryRow(context.Background(), "SELECT balance_nano,reserved_nano FROM wallets WHERE user_id=$1", e.carolID).Scan(&balance, &reserved); err != nil || balance != 9976000000 || reserved != 0 {
		t.Fatalf("wallet %d held %d err %v", balance, reserved, err)
	}
	call(e.ck, chat("m1"), 200, "")
	log = e.lastLog(e.admin, "model=m1")
	if log["fallbackPath"].([]any)[0].(map[string]any)["executionNode"] != "master" {
		t.Fatal(log)
	}
	files, _ := filepath.Glob(filepath.Join(dir, "*.json"))
	if len(files) != 0 {
		t.Fatal("acknowledged receipt retained")
	}
	fake.setMode("block")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	res := gwPost(t, ctx, edge.URL, "/v1/chat/completions", e.ck, `{"model":"local","stream":true,"messages":[{"role":"user","content":"hello"}]}`)
	if _, err := bufio.NewReader(res.Body).ReadString('\n'); err != nil {
		t.Fatal(err)
	}
	// An unrelated request must finish while the first stream is blocked.
	call("sk-invalid", chat("local"), 401, "error")
	if upgrades.Load() != 1 {
		t.Fatalf("wanted one multiplexed socket, got %d", upgrades.Load())
	}
	cancel()
	_ = res.Body.Close()
	select {
	case <-fake.ctxDone:
	case <-time.After(3 * time.Second):
		t.Fatal("edge did not cancel upstream")
	}
	fake.setMode("ok")
	// Disconnect the control transport inside the upstream handler, after admission.
	e.app.FlushLogs(t.Context())
	var before int64
	if err = e.pool.QueryRow(context.Background(), "SELECT balance_nano FROM wallets WHERE user_id=$1", e.carolID).Scan(&before); err != nil {
		t.Fatal(err)
	}
	for _, planMode := range []bool{false, true} {
		if planMode {
			plan := e.mustDo(e.admin, "POST", "/api/admin/billing/plans", map[string]any{"name": "edge plan", "duration": "30d", "models": []string{"local"}, "rules": []map[string]any{{"id": "5h", "label": "limit", "meter": "charge", "window": map[string]any{"kind": "session", "duration": "5h"}, "limit": "2"}}}, 201)
			e.mustDo(e.admin, "POST", "/api/admin/billing/subscriptions", map[string]any{"userId": e.carolID, "planId": plan["id"], "periods": 1}, 201)
		}
		drop.Store(true)
		call(e.ck, chat("local"), 200, "hello")
		files, _ = filepath.Glob(filepath.Join(dir, "*.json"))
		if len(files) != 1 {
			t.Fatalf("missing receipt: %v", files)
		}
		data, err := os.ReadFile(files[0])
		if err != nil || bytes.Contains(data, []byte(e.ck)) || bytes.Contains(data, []byte("messages")) {
			t.Fatal("bad receipt")
		}
		restarted, err := gateway.NewEdgeHandler(master.URL, "sh", secret, master.Client().Transport, tls.Client().Transport)
		if err != nil {
			t.Fatal(err)
		}
		if err = restarted.StartOutbox(t.Context(), dir); err != nil {
			t.Fatal(err)
		}
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			if _, err = os.Stat(files[0]); os.IsNotExist(err) {
				break
			}
			time.Sleep(20 * time.Millisecond)
		}
		if !os.IsNotExist(err) {
			t.Fatal("receipt not acknowledged")
		}
		req, _ := http.NewRequest("POST", master.URL+"/internal/edge/v1/settle", bytes.NewReader(data))
		req.Header.Set("Authorization", "Bearer "+secret)
		req.Header.Set("X-Omnigate-Node", "sh")
		response, err := master.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		response.Body.Close()
		if response.StatusCode != 204 {
			t.Fatal(response.StatusCode)
		}
		if err = e.pool.QueryRow(context.Background(), "SELECT balance_nano,reserved_nano FROM wallets WHERE user_id=$1", e.carolID).Scan(&balance, &reserved); err != nil || balance != before-12000000 || reserved != 0 {
			t.Fatalf("replay balance=%d before=%d reserved=%d err=%v", balance, before, reserved, err)
		}
		if planMode {
			var total int64
			if err = e.pool.QueryRow(t.Context(), "SELECT COALESCE(SUM(quota_charge_nano),0) FROM subscription_charges WHERE model='local'").Scan(&total); err != nil || total != 12000000 {
				t.Fatalf("replayed quota=%d err=%v", total, err)
			}
		}
	}
	_, ownerKey := e.key(e.admin, map[string]any{"name": "edge-owner"})
	checkOwner := func(model string) {
		t.Helper()
		call(ownerKey, chat(model), 200, "hello")
		entry := e.lastLog(e.admin, "model="+model+"&keyName=edge-owner")
		a := entry["fallbackPath"].([]any)[0].(map[string]any)
		if a["executionNode"] != "sh" || entry["channelTier"] != "own" ||
			entry["charge"] != "0" || entry["quotaCharge"] != "0" || entry["subscriptionId"] != nil ||
			entry["usage"].(map[string]any)["output"].(float64) <= 0 {
			t.Fatal(entry)
		}
	}
	checkOwner("local")
	checkMaster := func(model, scope string) {
		t.Helper()
		e.channel(e.admin, map[string]any{"name": model, "type": "openai", "baseUrl": tls.URL + "/v1", "scope": scope, "models": models(model)})
		// Only the worker trusts this TLS server. Check the routing decision
		// independently of Master's upstream certificate error.
		readBody(gwPost(t, t.Context(), edge.URL, "/v1/chat/completions", ownerKey, chat(model)))
		entry := e.lastLog(e.admin, "model="+model+"&keyName=edge-owner")
		if entry["fallbackPath"].([]any)[0].(map[string]any)["executionNode"] != "master" {
			t.Fatal(entry)
		}
	}
	checkMaster("unlisted-global", "global")
	// Losing the control link must never turn a free request into a wallet debit.
	drop.Store(true)
	call(ownerKey, chat("local"), 200, "hello")
	if files, err := filepath.Glob(filepath.Join(dir, "*.json")); err != nil || len(files) != 0 {
		t.Fatalf("free turn queued for settlement: %v %v", files, err)
	}
	jev := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		if !strings.Contains(string(raw), "inspect-this") {
			t.Error("missing full prompt for moderation")
		}
		_, _ = io.WriteString(w, `{"answers":{"c0":{"noul":0.98}}}`)
	}))
	defer jev.Close()
	cfg := control.DefaultConfig()
	cfg.Enabled = true
	cfg.BaseURL = jev.URL + "/v1"
	cfg.Categories = []string{"jailbreak | 检查"}
	cfg.Rules = []control.Rule{{ID: uuid.NewString(), Name: "edge", Enabled: true, ChannelIDs: []string{id}, Models: []string{"local"}, Action: "block"}}
	token := "jev-test-secret"
	e.mustDo(e.admin, "PUT", "/api/admin/control/settings", control.SaveInput{Config: cfg, APIKey: &token}, 200)
	call(e.ck, `{"model":"local","messages":[{"role":"user","content":"inspect-this"}]}`, 403, "error")
	if fake.hits.Load() != 7 {
		t.Fatal("Jev block bypassed")
	}
	// All-channel access needs an explicit grant and includes future channels.
	cfgNode["version"] = 3
	cfgNode["allChannels"] = true
	e.mustDo(e.admin, "PUT", path+"/sh", cfgNode, 422)
	cfgNode["channelIds"] = []string{}
	cfgNode["allChannels"] = false
	e.mustDo(e.admin, "PUT", path+"/sh", cfgNode, 422)
	delete(cfgNode, "allChannels") // no restriction means all
	e.mustDo(e.admin, "PUT", path+"/sh", cfgNode, 200)
	list = e.mustDo(e.admin, "GET", path, nil, 200)
	if list["items"].([]any)[0].(map[string]any)["allChannels"] != true {
		t.Fatal("missing all-channel grant")
	}
	e.channel(e.admin, map[string]any{"name": "later", "type": "openai", "baseUrl": tls.URL + "/v1", "scope": "global", "models": models("later")})
	e.mustDo(e.admin, "POST", "/api/admin/prices", map[string]any{"model": "later", "kind": "sell", "inputPerM": "1", "outputPerM": "2"}, 201)
	// The channel registry reloads asynchronously. Wait for discovery, never
	// retry the actual inference request under test.
	for deadline := time.Now().Add(3 * time.Second); ; {
		req := httptest.NewRequest(http.MethodGet, "/v1/models", nil)
		req.Header.Set("Authorization", "Bearer "+e.ck)
		rec := httptest.NewRecorder()
		master.Config.Handler.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("model discovery: %d %s", rec.Code, rec.Body)
		}
		if strings.Contains(rec.Body.String(), `"id":"later"`) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("new channel not visible: %s", rec.Body)
		}
		time.Sleep(20 * time.Millisecond)
	}
	call(e.ck, chat("later"), 200, "hello")
	log = e.lastLog(e.admin, "model=later")
	if log["fallbackPath"].([]any)[0].(map[string]any)["executionNode"] != "sh" {
		t.Fatal("new channel was not delegated")
	}
	checkOwner("later")
	checkMaster("private-owner", "private")
	plain := httptest.NewServer(http.HandlerFunc(fake.serve))
	defer plain.Close()
	e.channel(e.admin, map[string]any{"name": "plain", "type": "openai", "baseUrl": plain.URL + "/v1", "scope": "global", "models": models("plain")})
	checkOwner("plain")
	personal := e.channel(e.admin, map[string]any{"name": "personal", "type": "openai", "baseUrl": plain.URL + "/v1", "scope": "private", "config": map[string]any{"edgeEnabled": true}, "models": models("personal")})
	checkOwner("personal")
	options := e.mustDo(e.admin, "GET", "/api/personal-edge-options?channelId="+personal, nil, 200)
	if len(options["items"].([]any)) != 1 {
		t.Fatal(options)
	}
	options = e.mustDo(e.carol, "GET", "/api/personal-edge-options?channelId="+personal, nil, 200)
	if len(options["items"].([]any)) != 0 {
		t.Fatal("another owner's grant exposed")
	}
	userChannel := e.channel(e.carol, map[string]any{"name": "personal-user", "type": "openai", "baseUrl": pub(plain.URL) + "/v1", "scope": "private", "models": models("personal-user")})
	userPath := "/api/channels/" + userChannel
	ch := e.mustDo(e.carol, "GET", userPath, nil, 200)
	patch := map[string]any{"version": ch["version"], "config": map[string]any{"edgeEnabled": true}}
	e.mustDo(e.admin, "PATCH", userPath, patch, 422)
	e.mustDo(e.carol, "PATCH", userPath, patch, 200)
	checkPersonal := func(node string) {
		t.Helper()
		deadline := time.Now().Add(3 * time.Second)
		for {
			call(e.ck, chat("personal-user"), 200, "hello")
			entry := e.lastLog(e.admin, "model=personal-user")
			if entry["charge"] != "0" || entry["quotaCharge"] != "0" || entry["channelTier"] != "own" {
				t.Fatal(entry)
			}
			if entry["fallbackPath"].([]any)[0].(map[string]any)["executionNode"] == node {
				return
			}
			if time.Now().After(deadline) {
				t.Fatal(entry)
			}
		}
	}
	checkPersonal("sh")
	ch = e.mustDo(e.carol, "GET", userPath, nil, 200)
	e.mustDo(e.carol, "PATCH", userPath, map[string]any{"version": ch["version"], "config": map[string]any{"edgeEnabled": false}}, 200)
	checkPersonal("master")
	cfgNode["version"] = 4
	cfgNode["channelIds"] = []string{id}
	cfgNode["allChannels"] = false
	e.mustDo(e.admin, "PUT", path+"/sh", cfgNode, 200)
	call(ownerKey, chat("personal"), 200, "hello")
	log = e.lastLog(e.admin, "model=personal")
	if log["fallbackPath"].([]any)[0].(map[string]any)["executionNode"] != "master" {
		t.Fatal("removed grant still active")
	}
	e.mustDo(e.carol, "POST", "/api/channels", map[string]any{"name": "unauthorized", "type": "openai", "baseUrl": "https://example.com/v1", "apiKey": "sk-test-edge-123456", "scope": "private", "config": map[string]any{"edgeEnabled": true}, "models": models("unauthorized")}, 422)

	e.mustDo(e.admin, "DELETE", path+"/sh?version=5", nil, 200)
	call(e.ck, chat("local"), 502, "")
}
