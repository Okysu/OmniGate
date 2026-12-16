package gateway

import (
	"bytes"
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
	"github.com/hashicorp/yamux"
	"log/slog"
	"omnigate/internal/plugin/engine"
)

func TestEdgeMuxCompression(t *testing.T) {
	a, b := net.Pipe()
	defer a.Close()
	defer b.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	meter := &edgeMeter{started: time.Now()}
	sender, receiver := &muxWire{Conn: a, meter: meter}, &muxWire{Conn: b, meter: meter, limit: edgeMax}
	body := bytes.Repeat([]byte("prompt"), 10000)
	done := make(chan error, 1)
	go func() { done <- sender.Write(ctx, websocket.MessageBinary, body) }()
	k, got, err := receiver.Read(ctx)
	if err != nil || k != websocket.MessageBinary || !bytes.Equal(got, body) {
		t.Fatal("invalid payload", err)
	}
	if err = <-done; err != nil {
		t.Fatal(err)
	}
	h := http.Header{}
	meter.report(h, "secret", "nonce")
	v := readTraffic(h, "secret", "nonce")
	if v == nil || v.LinkUp < 50000 || v.LinkDown != v.LinkUp {
		t.Fatal(v)
	}
	receiver.SetReadLimit(1024)
	go func() { done <- sender.Write(ctx, websocket.MessageBinary, body) }()
	if _, _, err = receiver.Read(ctx); err == nil {
		t.Fatal("decoded limit ignored")
	}
	if err = <-done; err != nil {
		t.Fatal(err)
	}
}
func TestEdgeSites(t *testing.T) {
	root := t.TempDir()
	primary := edgeSite{Host: "a.test", Master: "https://a.example", ID: "sh", Secret: strings.Repeat("a", 32)}
	extra := `[{"host":"b.test","master":"https://b.example","id":"sh","secret":"` + strings.Repeat("b", 32) + `"}]`
	sites, err := newEdgeSites(primary, extra, root)
	if err != nil {
		t.Fatal(err)
	}
	defer sites.close()
	a, b := sites["a.test"], sites["b.test"]
	if a.dir != root || b.dir == root || a.meter == b.meter || a.slots != b.slots {
		t.Fatal("bad isolation")
	}
	for _, site := range sites {
		site.proxy = http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte(site.master)) })
	}
	for host, want := range map[string]string{"A.test:443": primary.Master, "b.test": "https://b.example", "unknown.test": ""} {
		dst := httptest.NewRecorder()
		req := httptest.NewRequest("GET", "https://"+host+"/v1/models", nil)
		req.Header.Set("X-Forwarded-Host", "b.test")
		sites.ServeHTTP(dst, req)
		if want == "" && dst.Code != 421 || want != "" && dst.Body.String() != want {
			t.Fatal(host, dst)
		}
	}
	for _, bad := range []string{strings.Replace(extra, "b.test", "a.test", 1), strings.Replace(extra, strings.Repeat("b", 32), primary.Secret, 1), "[]"} {
		if _, err = newEdgeSites(primary, bad, root); err == nil {
			t.Fatal("accepted invalid sites")
		}
	}
}

func TestEdgeSameHost(t *testing.T) {
	primary := edgeSite{Host: "edge.example", Master: "https://a.example", ID: "sh", Secret: strings.Repeat("a", 32)}
	extra := `[{"host":"edge.example","prefix":"b","master":"https://b.example","id":"sh","secret":"` + strings.Repeat("b", 32) + `"}]`
	sites, err := newEdgeSites(primary, extra, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer sites.close()
	for _, site := range sites {
		site.proxy = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { _, _ = w.Write([]byte(site.master + r.URL.RequestURI())) })
	}
	for path, want := range map[string]string{"/v1/models": "https://a.example/v1/models", "/b/v1/models?q=1": "https://b.example/v1/models?q=1", "/other/v1/models": "", "/b//v1/models": "", "/b/../v1/models": ""} {
		dst := httptest.NewRecorder()
		sites.ServeHTTP(dst, httptest.NewRequest("GET", "https://edge.example"+path, nil))
		if (want == "" && dst.Code < 400) || (want != "" && dst.Body.String() != want) {
			t.Fatalf("%s: %v", path, dst)
		}
	}
	for _, path := range []string{"/a/b/v1", "/../v1", "/v1/v1", "//v1", "/b/v1?x=1"} {
		if validEdgeBase("https://edge.example" + path) {
			t.Fatal(path)
		}
	}
	if !validEdgeBase("https://edge.example/b/v1") {
		t.Fatal("prefix refused")
	}
}
func TestEdgeProfiles(t *testing.T) {
	var cache profileCache
	var meta edgeMeta
	e := engine.New(engine.Config{}, slog.Default())
	known := cache.snapshot(&meta)
	job := edgeJob{MaxTokensField: "max_completion_tokens", Timeout: 42, GzipRequests: true}
	job.syncProfile(meta, "")
	if job.Profile == nil || cache.apply(&job, known, e) != nil || job.Timeout != 42 || !job.GzipRequests {
		t.Fatal("first profile")
	}
	var next edgeMeta
	snapshot := cache.snapshot(&next)
	reused := edgeJob{Timeout: 42, MaxTokensField: "max_completion_tokens", GzipRequests: true}
	reused.syncProfile(next, "")
	if reused.Profile != nil || cache.apply(&reused, snapshot, e) != nil || reused.Timeout != 42 {
		t.Fatal("cache miss")
	}
	changed := edgeJob{Timeout: 5}
	changed.syncProfile(next, "")
	if changed.Profile == nil {
		t.Fatal("missing profile update")
	}
	changed.Profile.Timeout = 42
	if cache.apply(&changed, snapshot, e) == nil {
		t.Fatal("accepted mismatched profile")
	}
}
func TestEdgeWarmPair(t *testing.T) {
	master := httptest.NewTLSServer(http.HandlerFunc(func(dst http.ResponseWriter, r *http.Request) {
		conn, err := websocket.Accept(dst, r, &websocket.AcceptOptions{Subprotocols: []string{muxProtocol}})
		if err != nil {
			return
		}
		defer conn.CloseNow()
		srv, err := yamux.Server(websocket.NetConn(r.Context(), conn, websocket.MessageBinary), muxConfig())
		if err != nil {
			return
		}
		defer srv.Close()
		<-srv.CloseChan()
	}))
	defer master.Close()
	w, err := NewEdgeHandler(master.URL, "test", strings.Repeat("x", 32), master.Client().Transport, nil)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer w.pool.close()
	defer w.second.close()
	defer cancel()
	w.warm(ctx)
	for w.meter.rtts[0].Load() == 0 || w.meter.rtts[1].Load() == 0 {
		select {
		case <-ctx.Done():
			t.Fatal("prewarm timeout")
		case <-time.After(10 * time.Millisecond):
		}
	}
	a, err := w.openTurn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer a.CloseNow()
	b, err := w.openTurn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer b.CloseNow()
	for i := range w.meter.links {
		if w.meter.links[i].Load().NumStreams() != 1 {
			t.Fatal("unbalanced links")
		}
	}
}
