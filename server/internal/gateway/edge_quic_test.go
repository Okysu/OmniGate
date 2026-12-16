package gateway

import (
	"context"
	"github.com/quic-go/quic-go/qlog"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestEdgeQUIC(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	node := EdgeNode{ID: "sh", BaseURL: "https://example.com/b/v1", Secret: strings.Repeat("b", 32), UDPPort: 4433, AllChannels: true}
	mgr := &EdgeManager{expires: time.Now().Add(time.Minute), current: &edgeSnapshot{nodes: []EdgeNode{node}}}
	handler := http.HandlerFunc(func(dst http.ResponseWriter, r *http.Request) {
		dst.WriteHeader(200)
		_, _ = io.WriteString(dst, "streamed")
	})
	master := httptest.NewTLSServer((&Gateway{}).WithEdges(handler, mgr))
	defer master.Close()
	a, _ := NewEdgeHandler("https://example.com", "sh", strings.Repeat("a", 32), master.Client().Transport, nil)
	b, _ := NewEdgeHandler(master.URL, "sh", node.Secret, master.Client().Transport, nil)
	defer b.pool.close()
	defer b.second.close()
	sites := edgeSites{"example.com": a, "example.com/b": b}
	l, err := sites.listenQUIC(ctx, "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	o := reverseOffer{node, b.cert, "example.com", handler}
	bad := o
	bad.node.Secret = strings.Repeat("x", 32)
	dial, end := context.WithTimeout(ctx, 5*time.Second)
	defer end()
	if mgr.connectQUIC(dial, dial, l.Addr().String(), bad) == nil {
		t.Fatal("unauthenticated master")
	}
	done := make(chan error, 1)
	go func() { done <- mgr.connectQUIC(ctx, dial, l.Addr().String(), o) }()
	for b.meter.quic.Load() == nil {
		select {
		case err := <-done:
			t.Fatal(err)
		case <-dial.Done():
			t.Fatal("timeout")
		case <-time.After(time.Millisecond * 5):
		}
	}
	if a.meter.quic.Load() != nil {
		t.Fatal("wrong site")
	}
	link := b.meter.quic.Load()
	held, err := b.openTurn(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer held.CloseNow()
	if link.stats().Active != 1 {
		t.Fatal("missing QUIC stream")
	}
	call := func() {
		req := httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(`{"model":"m","messages":[{"role":"user","content":"test"}]}`)).WithContext(dial)
		req.Header.Set("Authorization", "Bearer test")
		dst := httptest.NewRecorder()
		b.ServeHTTP(dst, req)
		if dst.Code != 200 || dst.Body.String() != "streamed" {
			t.Fatalf("%d %s", dst.Code, dst.Body.String())
		}
	}
	call()
	if b.meter.links[0].Load() != nil {
		t.Fatal("unexpected fallback")
	}
	held.CloseNow()
	if link.stats().Active != 0 {
		t.Fatal("leaked stream")
	}
	_ = link.conn.CloseWithError(0, "test")
	select {
	case <-done:
	case <-dial.Done():
		t.Fatal("stuck after disconnect")
	}
	mode := "quic"
	b.meter.mode.Store(&mode)
	if _, err = b.openTurn(dial); err == nil {
		t.Fatal("forced mode fell back")
	}
	b.meter.mode.Store(nil)
	call()
	if b.meter.links[0].Load() == nil {
		t.Fatal("no WS fallback")
	}
}

func TestEdgeRetransmission(t *testing.T) {
	tr := &streamTrace{}
	send := func(start, n int64) {
		tr.RecordEvent(qlog.PacketSent{Frames: []qlog.Frame{{Frame: &qlog.StreamFrame{StreamID: 1, Offset: start, Length: n}}}})
	}
	send(0, 80)
	send(80, 30)
	send(60, 20)
	send(90, 40)
	if got := tr.bytes.Load(); got != 40 {
		t.Fatal(got)
	}
}
