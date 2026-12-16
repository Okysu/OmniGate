package gateway

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"omnigate/internal/protocol"
)

func TestEdgeOnline(t *testing.T) {
	secret := strings.Repeat("z", 32)
	master := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != receiptPath || r.Header.Get("Authorization") != "Bearer "+secret {
			w.WriteHeader(403)
			return
		}
		w.WriteHeader(204)
	}))
	defer master.Close()
	worker, err := NewEdgeHandler(master.URL, "zj", secret, master.Client().Transport, nil)
	if err != nil {
		t.Fatal(err)
	}
	edge := httptest.NewTLSServer(worker)
	defer edge.Close()
	n := EdgeNode{ID: "zj", Secret: secret, BaseURL: edge.URL + "/v1"}
	if !validEdgeBase(n.BaseURL) || validEdgeBase("https://example.com/v1?bad") || !online(t.Context(), edge.Client(), n) {
		t.Fatal("mapped endpoint not detected")
	}
	n.Secret = "wrong"
	if online(t.Context(), edge.Client(), n) {
		t.Fatal("wrong node advertised")
	}
	n.Secret = secret
	master.Close()
	if online(t.Context(), edge.Client(), n) {
		t.Fatal("isolated node advertised")
	}
}
func TestEdgeConfig(t *testing.T) {
	for _, s := range []string{"{}", "[{}]", "[{\"id\":\"bad\",\"secret\":\"short\"}]"} {
		if _, err := ParseEdgeNodes(s); err == nil {
			t.Fatal("bad node accepted")
		}
	}
	if _, err := NewEdgeHandler("http://master.example", "sh", strings.Repeat("x", 32), nil, nil); err == nil {
		t.Fatal("insecure master")
	}
	body := []byte(`{"model":"m","stream":true,"messages":[{"role":"user","content":"private text"}],"tools":[{"name":"private tool"}]}`)
	info, _ := protocol.ParseInfo(protocol.OpenAIChat, body)
	r := httptest.NewRequest("POST", "/v1/chat/completions", nil)
	r.Header.Set("X-Forwarded-For", "spoof")
	m := summarize(r, protocol.OpenAIChat, info, body)
	if strings.Contains(string(m.Summary), "private") || m.Header.Get("X-Forwarded-For") != "" || m.Size != len(body) {
		t.Fatal("unexpected metadata")
	}
}
