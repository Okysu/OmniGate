package gateway

import (
	"context"
	"io"
	"net/http"
	"sync"
	"time"

	"github.com/hashicorp/yamux"
)

const duplexType = "application/vnd.omnigate.mux-v1"

type edgeDuplex struct {
	io.Reader
	io.Writer
	closeOnce sync.Once
	stop      func()
}

func (d *edgeDuplex) Close() error {
	d.closeOnce.Do(d.stop)
	return nil
}

// Probe only during warmup. A proxy can negotiate h2 and still buffer
// request or response bodies. Never put a user turn on an unproven link.
func (w *worker) dialDuplex(parent context.Context, headers http.Header) (*yamux.Session, error) {
	tr, ok := w.client.Transport.(*http.Transport)
	if !ok {
		return nil, errEncoding
	}
	// Independent transports keep the two links on separate TCP connections.
	t := tr.Clone()
	t.Protocols = new(http.Protocols)
	t.Protocols.SetHTTP2(true)
	client := *w.client
	client.Transport = t
	ctx, cancel := context.WithCancel(context.WithoutCancel(parent))
	timer := time.AfterFunc(3*time.Second, cancel)
	stop := context.AfterFunc(parent, cancel)
	defer timer.Stop()
	defer stop()
	in, out := io.Pipe()
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, w.master+edgePath, in)
	if err != nil {
		cancel()
		return nil, err
	}
	req.Header = headers.Clone()
	req.Header.Set("Content-Type", duplexType)
	req.Header.Set("Accept-Encoding", "identity")
	resp, err := client.Do(req)
	if err != nil {
		cancel()
		out.Close()
		t.CloseIdleConnections()
		return nil, err
	}
	conn := &edgeDuplex{Reader: resp.Body, Writer: out, stop: func() {
		cancel()
		out.Close()
		resp.Body.Close()
		t.CloseIdleConnections()
	}}
	if resp.ProtoMajor != 2 || resp.StatusCode != 200 || resp.Header.Get("Content-Type") != duplexType {
		conn.Close()
		return nil, errEncoding
	}
	cfg := muxConfig()
	cfg.EnableKeepAlive = false
	session, err := yamux.Client(conn, cfg)
	if err != nil {
		conn.Close()
		return nil, err
	}
	if _, err = session.Ping(); err != nil || !timer.Stop() || !stop() {
		session.Close()
		if err == nil {
			err = context.DeadlineExceeded
		}
		return nil, err
	}
	return session, nil
}

// A reverse proxy may speak HTTP/1.1 on the final hop. Keep all writes
// on the handler goroutine and flush each frame through the proxy.
func serveDuplex(dst http.ResponseWriter, r *http.Request, manager *EdgeManager, node EdgeNode, next http.Handler) {
	ctl := http.NewResponseController(dst)
	if r.ProtoMajor < 2 && ctl.EnableFullDuplex() != nil {
		dst.WriteHeader(http.StatusHTTPVersionNotSupported)
		return
	}
	dst.Header().Set("Content-Type", duplexType)
	dst.Header().Set("Cache-Control", "no-store, no-transform")
	dst.Header().Set("X-Accel-Buffering", "no")
	if ctl.Flush() != nil {
		return
	}
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	in, out := io.Pipe()
	defer in.Close()
	conn := &edgeDuplex{Reader: r.Body, Writer: out, stop: func() { out.Close(); r.Body.Close() }}
	defer conn.Close()
	host := r.Host
	go func() {
		defer conn.Close()
		serveLink(ctx, conn, manager, node, host, next)
	}()
	buf := make([]byte, 32<<10)
	for {
		n, err := in.Read(buf)
		if err != nil {
			return
		}
		if _, err = dst.Write(buf[:n]); err != nil || ctl.Flush() != nil {
			return
		}
	}
}
