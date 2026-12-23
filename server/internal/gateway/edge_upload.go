package gateway

import (
	"bytes"
	"context"
	"crypto/sha256"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/coder/websocket"
)

// Hints live only on the connection whose Master sent them. Reconnects,
// including rollbacks to older Masters, always start in pull mode.
type bodyHints struct {
	mu    sync.Mutex
	slots [256]struct {
		key   [32]byte
		until time.Time
	}
}

func (h *bodyHints) wants(k [32]byte) bool {
	if h == nil {
		return false
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	s := h.slots[k[0]]
	return s.key == k && time.Now().Before(s.until)
}

func (h *bodyHints) record(k [32]byte, wanted bool) {
	if h == nil {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	s := &h.slots[k[0]]
	if wanted {
		s.key = k
		s.until = time.Now().Add(time.Minute)
	} else if s.key == k {
		s.until = time.Time{}
	}
}

func uploadHint(conn edgeWire, r *http.Request, model string) (*bodyHints, [32]byte) {
	m, ok := conn.(*muxWire)
	if !ok {
		return nil, [32]byte{}
	}
	return m.hints, sha256.Sum256([]byte(presentedKey(r) + "\x00" + r.URL.Path + "\x00" + model))
}

// Retain at most 1 MiB of the original gzip stream during validation.
// Reuse it only after readJSONBody has verified the entire stream.
type gzipCopy struct {
	bytes.Buffer
	overflow bool
}

func (c *gzipCopy) Write(b []byte) (int, error) {
	if c.overflow || c.Len()+len(b) > 1<<20 {
		c.overflow = true
		return len(b), nil
	}
	return c.Buffer.Write(b)
}

func readEdgeUpload(w http.ResponseWriter, r *http.Request, stats *compressionStats, lease *bodyLease) ([]byte, []byte, error) {
	var copy gzipCopy
	if strings.EqualFold(r.Header.Get("Content-Encoding"), "gzip") && r.ContentLength <= 1<<20 {
		r.Body = struct {
			io.Reader
			io.Closer
		}{io.TeeReader(r.Body, &copy), r.Body}
	}
	body, err := readJSONBody(w, r, edgeMax, stats, lease)
	if err != nil || copy.overflow || copy.Len() >= len(body) {
		return body, nil, err
	}
	return body, copy.Bytes(), nil
}

func sendUpload(ctx context.Context, conn edgeWire, body, compressed []byte) error {
	if m, ok := conn.(*muxWire); ok && len(compressed) > 0 {
		if err := ctx.Err(); err != nil {
			return err
		}
		return m.writeFrame(ctx, [5]byte{128 | byte(websocket.MessageBinary)}, compressed, len(body))
	}
	return conn.Write(ctx, websocket.MessageBinary, body)
}
