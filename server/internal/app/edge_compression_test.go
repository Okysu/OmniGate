package app_test

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"omnigate/internal/gateway"
)

func TestEdgeChannelGzip(t *testing.T) {
	e := setupLimits(t)
	fake := newFakeUpstream(t)
	payload := strings.Repeat("testing compressed messages ", 400)
	serve := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		compressed := r.Header.Get("Content-Encoding") == "gzip"
		if compressed {
			z, err := gzip.NewReader(r.Body)
			if err != nil {
				t.Error(err)
				return
			}
			defer z.Close()
			r.Body = z
		}
		raw, err := io.ReadAll(r.Body)
		if err != nil || !bytes.Contains(raw, []byte(payload)) {
			t.Errorf("upstream content missing: %v", err)
			return
		}
		var info struct{ Model, Tenant string }
		if json.Unmarshal(raw, &info) != nil || compressed != strings.HasSuffix(info.Model, "-on") {
			t.Errorf("wrong upstream encoding %q on %q", r.Header.Get("Content-Encoding"), info.Model)
		}
		if strings.Contains(info.Model, "hook") || info.Model == "signed" {
			path := "/chat/completions"
			if info.Model == "local-hook-on" {
				path = "/responses"
			}
			if info.Tenant != "verified" || r.URL.Path != "/v1/custom"+path || r.Header.Get("X-Transformed") != "yes" {
				t.Errorf("lost transform: %q %q", info.Tenant, r.URL.Path)
			}
			if info.Model == "signed" && r.Header.Get("X-Custom-Key") == "" {
				t.Error("missing signature")
			}
			r.URL.Path = "/v1" + path
		}
		r.Body = io.NopCloser(bytes.NewReader(raw))
		fake.serve(w, r)
	})
	direct := httptest.NewServer(serve)
	defer direct.Close()
	local := httptest.NewTLSServer(serve)
	defer local.Close()
	publish := func(key string, signed bool) string {
		files := signerFiles("0.1.0", "")
		files["manifest.json"] = strings.ReplaceAll(files["manifest.json"], "acme.signer", key)
		src := strings.Replace(files["src/index.ts"], "req.body.tenant =", `if (req.body.model === "local-hook-on" && req.dialect !== "openai.responses") throw new Error("Responses required")
		req.headers["X-Transformed"] = "yes"
		req.body.tenant =`, 1)
		if !signed {
			delete(files, "tests/sign.json")
			files["manifest.json"] = strings.Replace(files["manifest.json"], `,"signRequest"`, "", 1)
			src = strings.Split(src, "  signRequest(")[0] + "})"
		}
		files["src/index.ts"] = src
		p := e.mustDo(e.admin, "POST", "/api/plugins", map[string]any{"id": key, "name": key, "template": "blank"}, 201)
		path := "/api/plugins/" + p["id"].(string)
		e.mustDo(e.admin, "PUT", path+"/draft", map[string]any{"files": files, "version": 1}, 200)
		v := e.mustDo(e.admin, "POST", path+"/draft/publish", nil, 201)
		id := v["id"].(string)
		e.mustDo(e.admin, "POST", path+"/versions/"+id+"/approve", map[string]any{"decision": "approve", "note": "reviewed"}, 200)
		return id
	}
	hook := publish("acme.transform", false)
	signer := publish("acme.signer", true)
	names := []string{"local-on", "local-off", "direct-on", "direct-off", "local-hook-on", "direct-hook-on", "signed"}
	var granted []string
	for _, name := range names {
		target := direct
		if strings.HasPrefix(name, "local") {
			target = local
		}
		cfg := map[string]any{"name": name, "type": "openai", "baseUrl": target.URL + "/v1", "scope": "global", "models": models(name), "config": map[string]any{"gzipRequests": strings.HasSuffix(name, "-on") || name == "signed"}}
		if strings.Contains(name, "hook") || name == "signed" {
			cfg["pluginVersionId"] = hook
			if name == "signed" {
				cfg["pluginVersionId"] = signer
			}
			cfg["pluginConfig"] = map[string]any{"tenant": "verified"}
		}
		if name == "local-hook-on" {
			cfg["models"] = []map[string]string{{"model": name, "upstreamProtocol": "responses"}}
		}
		id := e.channel(e.admin, cfg)
		if target == local {
			granted = append(granted, id)
		}
		e.mustDo(e.admin, "POST", "/api/admin/prices", map[string]any{"model": name, "kind": "sell", "inputPerM": "1", "outputPerM": "2"}, 201)
	}
	// HTTPS and platform ownership alone must not make a signer eligible.
	signedTLS := e.channel(e.admin, map[string]any{"name": "signed-tls", "pluginVersionId": signer, "baseUrl": local.URL + "/v1", "scope": "global", "models": models("signed-tls")})
	secret := strings.Repeat("c", 32)
	e.mustDo(e.admin, "POST", "/api/admin/edges", map[string]any{"id": "sh", "secret": secret, "channelIds": []string{signedTLS}, "enabled": true, "baseUrl": "https://example.org/v1", "version": 0}, 422)
	e.mustDo(e.admin, "POST", "/api/admin/edges", map[string]any{"id": "sh", "secret": secret, "channelIds": granted, "enabled": true, "baseUrl": "https://example.org/v1", "version": 0}, 200)
	master := httptest.NewTLSServer(e.app.Handler())
	defer master.Close()
	worker, err := gateway.NewEdgeHandler(master.URL, "sh", secret, master.Client().Transport, local.Client().Transport)
	if err != nil {
		t.Fatal(err)
	}
	edge := httptest.NewServer(worker)
	defer edge.Close()
	for _, name := range names {
		target := edge
		if strings.HasPrefix(name, "direct") {
			target = master
		}
		var data bytes.Buffer
		z := gzip.NewWriter(&data)
		if err := json.NewEncoder(z).Encode(map[string]any{"model": name, "stream": true, "messages": []map[string]string{{"role": "user", "content": payload}}}); err != nil {
			t.Fatal(err)
		}
		if err := z.Close(); err != nil {
			t.Fatal(err)
		}
		req, _ := http.NewRequestWithContext(t.Context(), http.MethodPost, target.URL+"/v1/chat/completions", &data)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+e.ck)
		req.Header.Set("Content-Encoding", "gzip")
		req.Header.Set("Accept-Encoding", "gzip")
		resp, err := target.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		b, err := io.ReadAll(resp.Body)
		resp.Body.Close()
		if err != nil || resp.StatusCode != 200 || resp.Header.Get("Content-Encoding") != "gzip" {
			t.Fatalf("%s %d %s %v", name, resp.StatusCode, b, err)
		}
		reader, err := gzip.NewReader(bytes.NewReader(b))
		if err != nil {
			t.Fatal(err)
		}
		decoded, err := io.ReadAll(reader)
		reader.Close()
		if err != nil || !bytes.Contains(decoded, []byte("[DONE]")) {
			t.Fatalf("%s: %v %q", name, err, decoded)
		}
	}
	if int(fake.hits.Load()) != len(names) {
		t.Fatal("unexpected retry", fake.hits.Load())
	}
}
