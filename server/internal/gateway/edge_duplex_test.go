package gateway

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestEdgeDuplex(t *testing.T) {
	for _, h2 := range []bool{true, false} {
		name := "http2"
		if !h2 {
			name = "ws-fallback"
		}
		t.Run(name, func(t *testing.T) {
			node := EdgeNode{ID: "local", Secret: strings.Repeat("m", 32), AllChannels: true}
			mgr := &EdgeManager{expires: time.Now().Add(time.Minute), current: &edgeSnapshot{nodes: []EdgeNode{node}}}
			next := http.HandlerFunc(func(dst http.ResponseWriter, r *http.Request) {
				dst.WriteHeader(200)
				_, _ = io.WriteString(dst, "ok")
			})
			srv := httptest.NewUnstartedServer((&Gateway{}).WithEdges(next, mgr))
			srv.EnableHTTP2 = h2
			srv.StartTLS()
			defer srv.Close()
			w, err := NewEdgeHandler(srv.URL, node.ID, node.Secret, srv.Client().Transport, nil)
			if err != nil {
				t.Fatal(err)
			}
			defer w.pool.close()
			w.preferH2 = true
			ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
			_, err = w.acquireTurn(ctx, &w.pool, true)
			cancel()
			if err != nil || w.meter.h2[0].Load() != h2 {
				t.Fatalf("h2=%v err=%v", w.meter.h2[0].Load(), err)
			}
			for range 2 {
				ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
				defer cancel()
				r := httptest.NewRequest("POST", "/v1/chat/completions", strings.NewReader(`{"model":"m","messages":[{"role":"user","content":"test"}]}`)).WithContext(ctx)
				r.Header.Set("Authorization", "Bearer test")
				dst := httptest.NewRecorder()
				w.ServeHTTP(dst, r)
				if dst.Code != 200 || dst.Body.String() != "ok" {
					t.Fatalf("%d %s", dst.Code, dst.Body.String())
				}
			}
		})
	}
}

func TestEdgeDuplexBufferedProxy(t *testing.T) {
	handler := http.HandlerFunc(func(dst http.ResponseWriter, r *http.Request) {
		if r.Method == "POST" {
			// A proxy that waits until EOF before forwarding cannot carry duplex traffic.
			_, _ = io.Copy(io.Discard, r.Body)
			return
		}
		node := EdgeNode{ID: "local", Secret: strings.Repeat("m", 32), AllChannels: true}
		manager := &EdgeManager{expires: time.Now().Add(time.Minute), current: &edgeSnapshot{nodes: []EdgeNode{node}}}
		(&Gateway{}).WithEdges(http.NotFoundHandler(), manager).ServeHTTP(dst, r)
	})
	srv := httptest.NewUnstartedServer(handler)
	srv.EnableHTTP2 = true
	srv.StartTLS()
	defer srv.Close()
	w, err := NewEdgeHandler(srv.URL, "local", strings.Repeat("m", 32), srv.Client().Transport, nil)
	if err != nil {
		t.Fatal(err)
	}
	w.preferH2 = true
	defer w.pool.close()
	ctx, cancel := context.WithTimeout(t.Context(), 7*time.Second)
	defer cancel()
	if _, err = w.acquireTurn(ctx, &w.pool, true); err != nil || w.meter.h2[0].Load() || w.pool.session == nil {
		t.Fatalf("expected WS fallback, got %v", err)
	}
}
