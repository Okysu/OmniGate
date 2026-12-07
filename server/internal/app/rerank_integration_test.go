package app_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestRerankEndpoint(t *testing.T) {
	e := setupGateway(t)
	const response = `{"results":[{"index":1,"relevance_score":0.98,"document":{"text":"b"}}],"usage":{"total_tokens":8}}`
	up := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Model           string   `json:"model"`
			Query           string   `json:"query"`
			Documents       []string `json:"documents"`
			TopN            int      `json:"top_n"`
			ReturnDocuments bool     `json:"return_documents"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || r.URL.Path != "/v1/rerank" ||
			body.Model != "up-rank" || body.Query != "q" || len(body.Documents) != 2 || body.TopN != 1 || !body.ReturnDocuments {
			t.Errorf("unexpected upstream request %s, %+v: %v", r.URL.Path, body, err)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, response)
	}))
	defer up.Close()
	e.platformChannel(map[string]any{"name": "ranking", "type": "openai", "scope": "global", "baseUrl": up.URL + "/v1", "models": imgModels("rank", "up-rank")})
	e.mustDo(e.admin, "POST", "/api/admin/prices", map[string]any{"kind": "sell", "model": "rank", "inputPerM": "1000"}, 201)
	e.enforceBilling()
	e.credit(e.userID(e.carol), "10")
	_, key := e.key(e.carol, map[string]any{"name": "rank-key"})
	send := func(body string) (int, string) {
		code, _, raw := readBody(gwPost(t, context.Background(), e.h.srv.URL, "/v1/rerank", key, body))
		return code, raw
	}
	for _, bad := range []string{
		`{"model":"rank","documents":["a"]}`,
		`{"model":"rank","query":"q","documents":[]}`,
		`{"model":"rank","query":"q","documents":["a",42]}`,
		`{"model":"rank","query":"q","documents":["a"],"stream":true}`,
	} {
		if code, raw := send(bad); code != 400 {
			t.Fatalf("invalid request %d %s", code, raw)
		}
	}
	const request = `{"model":"rank","query":"q","documents":["a","b"],"top_n":1,"return_documents":true}`
	if code, raw := send(request); code != 200 || raw != response {
		t.Fatalf("rerank = %d %s", code, raw)
	}
	log := e.lastLog(e.carol, "model=rank&status=success")
	if log["inbound"] != "rerank" || log["charge"] != "0.008" {
		t.Fatal(log)
	}
	plan := e.mustDo(e.admin, "POST", "/api/admin/billing/plans", map[string]any{
		"name": "重排套餐", "duration": "30d", "models": []string{"rank"},
		"rules": []map[string]any{{"id": "input", "meter": "tokens.input", "window": map[string]string{"kind": "lifetime"}, "limit": "8"}},
	}, 201)
	sub := e.mustDo(e.admin, "POST", "/api/admin/billing/subscriptions", map[string]any{
		"userId": e.userID(e.carol), "planId": plan["id"], "periods": 1,
	}, 201)
	if code, raw := send(request); code != 200 || raw != response {
		t.Fatalf("subscription rerank = %d %s", code, raw)
	}
	e.expectUsed(e.carol, sub["id"].(string), map[string]string{"input": "8"})
	if wallet := e.mustDo(e.carol, "GET", "/api/billing/wallet", nil, 200); wallet["balance"] != "9.992" {
		t.Fatal(wallet)
	}
}
