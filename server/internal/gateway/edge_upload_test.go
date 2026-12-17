package gateway

import (
	"bytes"
	"compress/gzip"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestEdgeUpload(t *testing.T) {
	var data bytes.Buffer
	data.WriteString(`{"model":"m","messages":[{"role":"user","content":"`)
	for i := 1; i <= 5500; i++ {
		fmt.Fprintf(&data, "item %d value %06d status ok\\r\\n", i, (i*73471)%900000+100000)
	}
	data.WriteString(`"}]}`)
	var gz bytes.Buffer
	z, _ := gzip.NewWriterLevel(&gz, 5)
	_, _ = z.Write(data.Bytes())
	_ = z.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	n := EdgeNode{ID: "sh", Secret: strings.Repeat("a", 32), AllChannels: true, UDPPort: 4433, BaseURL: "https://example.com/v1"}
	mgr := &EdgeManager{expires: time.Now().Add(time.Minute), current: &edgeSnapshot{nodes: []EdgeNode{n}}}
	w, err := NewEdgeHandler("https://example.com", "sh", n.Secret, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	mode := "quic"
	w.meter.mode.Store(&mode)
	l, err := (edgeSites{"example.com": w}).listenQUIC(ctx, "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	g := &Gateway{opts: Options{MaxBodyBytes: edgeMax}}
	handler := http.HandlerFunc(func(dst http.ResponseWriter, r *http.Request) {
		st := &reqState{dialect: edgeDialect(r.URL.Path)}
		if problem := g.readRequest(dst, r, st); problem != nil {
			t.Error(problem)
			dst.WriteHeader(400)
			return
		}
		if st.edge.meta.BodyFollows {
			dst.Header().Set("X-Pushed", "yes")
		}
		if r.Header.Get("X-Skip") == "" {
			b, e := st.fullBody()
			if e != nil || !bytes.Equal(b, data.Bytes()) {
				t.Errorf("body %d %v", len(b), e)
			}
		}
		dst.WriteHeader(200)
	})
	target := l.Addr().String()
	go func() { _ = mgr.connectQUIC(ctx, ctx, target, reverseOffer{n, w.cert, "example.com", handler}) }()
	for w.meter.quic.Load() == nil {
		if ctx.Err() != nil {
			t.Fatal(ctx.Err())
		}
		time.Sleep(time.Millisecond)
	}
	call := func(key string, skip, push bool) {
		req := httptest.NewRequest("POST", "/v1/chat/completions", bytes.NewReader(gz.Bytes())).WithContext(ctx)
		req.Header.Set("Authorization", "Bearer "+key)
		req.Header.Set("Content-Encoding", "gzip")
		if skip {
			req.Header.Set("X-Skip", "1")
		}
		dst := httptest.NewRecorder()
		before := w.meter.linkUp.Load()
		start := time.Now()
		w.ServeHTTP(dst, req)
		t.Logf("body=%d compressed=%d proactive=%v duration=%v", data.Len(), gz.Len(), push, time.Since(start))
		if dst.Code != 200 || (dst.Header().Get("X-Pushed") == "yes") != push {
			t.Fatalf("status %d headers %v", dst.Code, dst.Header())
		}
		if !skip && w.meter.linkUp.Load()-before != int64(data.Len()-gz.Len()) {
			t.Fatal("did not reuse original compressed bytes")
		}
	}
	call("a", false, false)
	call("a", false, true)
	call("b", true, false)
	call("a", true, true)
	call("a", false, false)
}
