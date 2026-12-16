package gateway

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/subtle"
	"encoding/binary"
	"encoding/json"
	"io"
	"log/slog"
	"net"
	"net/http"
	"sync"
	"time"

	"github.com/coder/websocket"
	"github.com/hashicorp/yamux"
)

const muxProtocol = "omnigate.yamux.v1"

type edgeWire interface {
	Read(context.Context) (websocket.MessageType, []byte, error)
	Write(context.Context, websocket.MessageType, []byte) error
	SetReadLimit(int64)
	CloseNow() error
}

func sendEdge(ctx context.Context, c edgeWire, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return c.Write(ctx, websocket.MessageText, b)
}

// Each yamux stream carries one turn. Lengths bound both the encoded and
// decoded message. Compress binary payloads only, never command credentials.
type muxWire struct {
	net.Conn
	limit int64
	meter *edgeMeter // counters live on the worker only
}

func (c *muxWire) SetReadLimit(n int64) { c.limit = n }
func (c *muxWire) CloseNow() error      { return c.Close() }
func (c *muxWire) Write(ctx context.Context, k websocket.MessageType, b []byte) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	raw := len(b)
	if raw > 65<<20 {
		return errEncoding
	}
	var h [5]byte
	h[0] = byte(k)
	if k == websocket.MessageBinary && raw >= 1024 {
		var buf bytes.Buffer
		z, _ := gzip.NewWriterLevel(&buf, gzip.BestSpeed)
		if _, err := z.Write(b); err != nil {
			return err
		}
		if err := z.Close(); err != nil {
			return err
		}
		if buf.Len() < raw {
			b = buf.Bytes()
			h[0] |= 128
		}
	}
	binary.BigEndian.PutUint32(h[1:], uint32(len(b)))
	deadline, _ := ctx.Deadline()
	if err := c.SetWriteDeadline(deadline); err != nil {
		return err
	}
	stop := context.AfterFunc(ctx, func() { _ = c.Close() })
	defer stop()
	if len(b) < 1024 && raw == len(b) {
		_, err := c.Conn.Write(append(h[:], b...))
		return err
	}
	if _, err := c.Conn.Write(h[:]); err != nil {
		return err
	}

	_, err := c.Conn.Write(b)
	if err == nil && c.meter != nil {
		c.meter.linkUp.Add(int64(raw - len(b)))
	}
	return err
}
func (c *muxWire) Read(ctx context.Context) (websocket.MessageType, []byte, error) {
	deadline, _ := ctx.Deadline()
	if err := c.SetReadDeadline(deadline); err != nil {
		return 0, nil, err
	}
	stop := context.AfterFunc(ctx, func() { _ = c.SetReadDeadline(time.Now()) })
	defer stop()
	var h [5]byte
	if _, err := io.ReadFull(c.Conn, h[:]); err != nil {
		return 0, nil, err
	}
	n := int64(binary.BigEndian.Uint32(h[1:]))
	k := websocket.MessageType(h[0] & 127)
	if n > c.limit || (k != websocket.MessageText && k != websocket.MessageBinary) {
		return 0, nil, errEncoding
	}
	b := make([]byte, n)
	if _, err := io.ReadFull(c.Conn, b); err != nil {
		return 0, nil, err
	}
	if h[0]&128 != 0 {
		if k != websocket.MessageBinary {
			return 0, nil, errEncoding
		}
		z, err := gzip.NewReader(bytes.NewReader(b))
		if err != nil {
			return 0, nil, err
		}
		defer z.Close()
		b, err = io.ReadAll(io.LimitReader(z, c.limit+1))
		if err != nil || int64(len(b)) > c.limit {
			return 0, nil, errEncoding
		}
		if c.meter != nil {
			c.meter.linkDown.Add(int64(len(b)) - n)
		}
	}
	return k, b, nil
}

func muxConfig() *yamux.Config {
	cfg := yamux.DefaultConfig()
	cfg.LogOutput = io.Discard
	cfg.MaxStreamWindowSize = 1 << 20
	cfg.StreamOpenTimeout = 12 * time.Second
	cfg.StreamCloseTimeout = 15 * time.Second
	return cfg
}

type edgePool struct {
	mu      sync.Mutex
	session *yamux.Session
}

func (p *edgePool) close() {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.session != nil {
		_ = p.session.Close()
	}
}

// Choose a live connection with fewer active streams. Never replay a turn after sending metadata.
func (w *worker) openTurn(ctx context.Context) (edgeWire, error) {
	p := &w.pool
	a, b := w.meter.links[0].Load(), w.meter.links[1].Load()
	if b != nil && !b.IsClosed() && (a == nil || a.IsClosed() || b.NumStreams() < a.NumStreams()) {
		p = &w.second
	}
	wire, err := w.acquireTurn(ctx, p, false)
	if err != nil && ctx.Err() == nil {
		// Still before the first metadata write. Only try an already live sibling.
		if p == &w.pool && b != nil && !b.IsClosed() {
			return w.acquireTurn(ctx, &w.second, false)
		}
		if p == &w.second && a != nil && !a.IsClosed() {
			return w.acquireTurn(ctx, &w.pool, false)
		}
	}
	return wire, err
}

func (w *worker) warm(ctx context.Context) {
	for _, p := range []*edgePool{&w.pool, &w.second} {
		go func() {
			for ctx.Err() == nil {
				dial, stop := context.WithTimeout(ctx, 12*time.Second)
				legacy, err := w.acquireTurn(dial, p, true)
				stop()
				if legacy != nil {
					_ = legacy.CloseNow()
					return
				}
				wait := 10 * time.Second
				if err != nil {
					wait = 30 * time.Second
				}
				select {
				case <-ctx.Done():
					return
				case <-time.After(wait):
				}
			}
		}()
	}
}

func (w *worker) acquireTurn(ctx context.Context, p *edgePool, warm bool) (edgeWire, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if p.session == nil || p.session.IsClosed() {
		headers := http.Header{}
		headers.Set("Authorization", "Bearer "+w.secret)
		headers.Set("X-Omnigate-Node", w.node)
		conn, _, err := websocket.Dial(ctx, w.endpoint, &websocket.DialOptions{HTTPClient: w.client, HTTPHeader: headers, Subprotocols: []string{muxProtocol}, CompressionMode: websocket.CompressionNoContextTakeover})
		if err != nil {
			return nil, err
		}
		if conn.Subprotocol() != muxProtocol {
			return conn, nil
		}
		cfg := muxConfig()
		cfg.EnableKeepAlive = false // measured pings below also provide liveness
		s, err := yamux.Client(websocket.NetConn(context.Background(), conn, websocket.MessageBinary), cfg)
		if err != nil {
			_ = conn.CloseNow()
			return nil, err
		}
		p.session = s
		idx := 0
		if p == &w.second {
			idx = 1
		}
		w.meter.links[idx].Store(s)
		w.meter.rtts[idx].Store(0)
		go w.monitorLink(s, idx)
	}
	if warm {
		return nil, nil
	}
	stream, err := p.session.OpenStream()
	if err != nil {
		return nil, err
	}
	return &muxWire{Conn: stream, meter: w.meter}, nil
}
func (w *worker) monitorLink(s *yamux.Session, idx int) {
	tick := time.NewTicker(10 * time.Second)
	defer tick.Stop()
	defer w.meter.links[idx].CompareAndSwap(s, nil)
	for {
		d, err := s.Ping()
		if err != nil {
			_ = s.Close()
			return
		}
		if w.meter.links[idx].Load() != s {
			return
		}
		w.meter.rtts[idx].Store(max(1, d.Milliseconds()))
		select {
		case <-s.CloseChan():
			return
		case <-tick.C:
		}
	}
}

func serveMux(ctx context.Context, conn *websocket.Conn, manager *EdgeManager, node EdgeNode, host string, next http.Handler) {
	session, err := yamux.Server(websocket.NetConn(ctx, conn, websocket.MessageBinary), muxConfig())
	if err != nil {
		return
	}
	defer session.Close()
	slots := make(chan struct{}, 32)
	for {
		stream, err := session.AcceptStreamWithContext(ctx)
		if err != nil {
			return
		}
		select {
		case slots <- struct{}{}:
		default:
			_ = stream.Close()
			continue
		}
		go func() {
			defer func() {
				<-slots
				if v := recover(); v != nil && v != http.ErrAbortHandler {
					slog.Error("edge turn panic")
				}
			}()
			defer stream.Close()
			// Reload grants per request so a persistent connection cannot pin old access.
			snapshot, err := manager.snapshot(ctx)
			if err != nil {
				return
			}
			for _, current := range snapshot.nodes {
				if current.ID == node.ID && !current.Disabled && subtle.ConstantTimeCompare([]byte(current.Secret), []byte(node.Secret)) == 1 {
					serveTurn(ctx, &muxWire{Conn: stream}, current, host, next)
					return
				}
			}
			_ = session.Close()
		}()
	}
}
