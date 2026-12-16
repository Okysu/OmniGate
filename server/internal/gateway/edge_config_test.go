package gateway

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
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
	if !validEdgeBase(n.BaseURL) || validEdgeBase("https://example.com/v1?bad") || !probe(t.Context(), edge.Client(), n).Online {
		t.Fatal("mapped endpoint not detected")
	}
	if got := probe(t.Context(), edge.Client(), n); got.Pending != nil || got.Latency == nil {
		t.Fatal("missing outbox should report unknown")
	}
	dir := t.TempDir()
	for _, name := range []string{"pending-01.json", "pending-02.json", "pending-03", "unrelated.json"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("{}"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	queued, err := NewEdgeHandler(master.URL, "zj", secret, master.Client().Transport, nil)
	if err != nil {
		t.Fatal(err)
	}
	queued.dir = dir
	queueServer := httptest.NewTLSServer(queued)
	defer queueServer.Close()
	withQueue := n
	withQueue.BaseURL = queueServer.URL + "/v1"
	if got := probe(t.Context(), queueServer.Client(), withQueue); got.Pending == nil || *got.Pending != 2 {
		t.Fatalf("queue count: %+v", got)
	}
	n.Secret = "wrong"
	if probe(t.Context(), edge.Client(), n).Online {
		t.Fatal("wrong node advertised")
	}
	n.Secret = secret
	master.Close()
	if probe(t.Context(), edge.Client(), n).Online {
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
	info, summary, _ := protocol.ParseEdgeInfo(protocol.OpenAIChat, body)
	r := httptest.NewRequest("POST", "/v1/chat/completions", nil)
	r.Header.Set("X-Forwarded-For", "spoof")
	m := summarize(r, protocol.OpenAIChat, info, body, summary)
	if strings.Contains(string(m.Summary), "private") || m.Header.Get("X-Forwarded-For") != "" || m.Size != len(body) {
		t.Fatal("unexpected metadata")
	}
}
