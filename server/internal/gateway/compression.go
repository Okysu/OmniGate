package gateway

import (
	"bytes"
	"compress/gzip"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync/atomic"
)

// Saved bytes are signed: short SSE streams can grow after gzip framing.
type compressionStats struct {
	client, upstream, stream atomic.Int64
}

type countedReader struct {
	io.Reader
	size int64
}

func (c *countedReader) Read(b []byte) (int, error) {
	n, err := c.Reader.Read(b)
	c.size += int64(n)
	return n, err
}

const (
	defaultBodyBytes = 64 << 20
	largeThreshold   = 32 << 20
)

// Shared by all tenants of a process. Hold a slot until the handler has
// finished using the body, including retries and upstream streaming.
var largeSlots = make(chan struct{}, 2)
var errLargeBusy = errors.New("large request capacity reached, retry later")

type bodyLease struct {
	held bool
}

func (l *bodyLease) admit(size int64) error {
	if size <= largeThreshold || l.held {
		return nil
	}
	select {
	case largeSlots <- struct{}{}:
		l.held = true
		return nil
	default:
		return errLargeBusy
	}
}

func (l *bodyLease) release() {
	if l.held {
		<-largeSlots
		l.held = false
	}
}

// Check decoded bytes as they arrive, including chunked and gzip requests.
type admittedReader struct {
	io.Reader
	lease *bodyLease
	size  int64
}

func (r *admittedReader) Read(p []byte) (int, error) {
	if !r.lease.held && int64(len(p)) > largeThreshold+1-r.size {
		p = p[:largeThreshold+1-r.size]
	}
	n, err := r.Reader.Read(p)
	r.size += int64(n)
	if e := r.lease.admit(r.size); e != nil {
		return 0, e
	}
	return n, err
}

var errEncoding = errors.New("invalid or unsupported request compression")

// Bound the compressed input and the full decoded stream independently,
// including concatenated gzip members. Read to EOF to validate the checksum.
func readJSONBody(w http.ResponseWriter, r *http.Request, limit int64, stats *compressionStats, lease *bodyLease) ([]byte, error) {
	if r.ContentLength > limit {
		return nil, &http.MaxBytesError{Limit: limit}
	}
	raw := http.MaxBytesReader(w, r.Body, limit)
	enc := strings.TrimSpace(strings.Join(r.Header.Values("Content-Encoding"), ","))
	if enc == "" || strings.EqualFold(enc, "identity") {
		r.Header.Del("Content-Encoding")
		if err := lease.admit(r.ContentLength); err != nil {
			return nil, err
		}
		// HTTP bounds the body to Content-Length. Avoid a second full copy
		// for large, uncompressed uploads. Probe for EOF to catch mismatched
		// lengths on internal requests too.
		if r.ContentLength > largeThreshold && r.ContentLength <= defaultBodyBytes {
			body := make([]byte, r.ContentLength)
			if _, err := io.ReadFull(raw, body); err != nil {
				return nil, err
			}
			var probe [1]byte
			if _, err := io.ReadFull(raw, probe[:]); err != io.EOF {
				if err == nil {
					err = errors.New("body exceeds declared content length")
				}
				return nil, err
			}
			return body, nil
		}
		return io.ReadAll(&admittedReader{Reader: raw, lease: lease})
	}
	if !strings.EqualFold(enc, "gzip") {
		return nil, errEncoding
	}
	counter := &countedReader{Reader: raw}
	gz, err := gzip.NewReader(counter)
	if err != nil {
		return nil, errors.Join(errEncoding, err)
	}
	defer gz.Close()
	body, err := io.ReadAll(&admittedReader{Reader: http.MaxBytesReader(w, gz, limit), lease: lease})
	if err != nil {
		return nil, errors.Join(errEncoding, err)
	}
	r.Header.Del("Content-Encoding")
	r.Header.Del("Content-Length")
	r.ContentLength = int64(len(body))
	r.GetBody = nil
	if stats != nil {
		stats.client.Add(int64(len(body)) - counter.size)
	}
	return body, nil
}

// Only count a saving once the transport has consumed the complete body.
type compressedUpload struct {
	reader *bytes.Reader
	stats  *compressionStats
	saved  int64
}

func (c *compressedUpload) Read(b []byte) (int, error) {
	n, err := c.reader.Read(b)
	if c.reader.Len() == 0 && c.stats != nil {
		c.stats.upstream.Add(c.saved)
		c.stats = nil
	}
	return n, err
}
func gzipUpstream(req *http.Request, body []byte, stats *compressionStats) {
	if len(body) < 1024 || req.Header.Get("Content-Encoding") != "" || req.Header.Get("Content-MD5") != "" || req.Header.Get("Content-Digest") != "" || req.Header.Get("Digest") != "" {
		return
	}
	var buf bytes.Buffer
	z, _ := gzip.NewWriterLevel(&buf, gzip.BestSpeed)
	if _, err := z.Write(body); err != nil {
		return
	}
	if err := z.Close(); err != nil || buf.Len() >= len(body) {
		return
	}
	data := buf.Bytes()
	req.Header.Set("Content-Encoding", "gzip")
	req.Header.Del("Content-Length")
	req.ContentLength = int64(len(data))
	req.Body = io.NopCloser(&compressedUpload{reader: bytes.NewReader(data), stats: stats, saved: int64(len(body) - len(data))})
	req.GetBody = func() (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader(data)), nil }
}

func acceptsGzip(h http.Header) bool {
	wildcard := false
	for _, item := range strings.Split(strings.Join(h.Values("Accept-Encoding"), ","), ",") {
		name, params, _ := strings.Cut(item, ";")
		name = strings.ToLower(strings.TrimSpace(name))
		if name != "gzip" && name != "*" {
			continue
		}
		allowed := true
		for _, param := range strings.Split(params, ";") {
			k, v, ok := strings.Cut(param, "=")
			if ok && strings.EqualFold(strings.TrimSpace(k), "q") {
				q, err := strconv.ParseFloat(strings.TrimSpace(v), 64)
				allowed = err == nil && q > 0 && q <= 1
			}
		}
		if name == "gzip" {
			return allowed
		}
		wildcard = allowed
	}
	return wildcard
}

type compressedStream struct {
	http.ResponseWriter
	enabled       bool
	stats         *compressionStats
	sent          bool
	compressor    *gzip.Writer
	input, output int64
	flushErr      error
}
type streamSink struct{ stream *compressedStream }

func (s streamSink) Write(p []byte) (int, error) {
	n, err := s.stream.ResponseWriter.Write(p)
	s.stream.output += int64(n)
	return n, err
}
func (w *compressedStream) Unwrap() http.ResponseWriter { return w.ResponseWriter }
func (w *compressedStream) WriteHeader(status int) {
	if w.sent {
		return
	}
	w.sent = true
	h := w.Header()
	if status == http.StatusOK && strings.EqualFold(strings.TrimSpace(strings.SplitN(h.Get("Content-Type"), ";", 2)[0]), "text/event-stream") {
		h.Add("Vary", "Accept-Encoding")
		if w.enabled && h.Get("Content-Encoding") == "" {
			h.Del("Content-Length")
			h.Set("Content-Encoding", "gzip")
			w.compressor, _ = gzip.NewWriterLevel(streamSink{w}, gzip.BestSpeed)
		}
	}
	w.ResponseWriter.WriteHeader(status)
}
func (w *compressedStream) Write(p []byte) (int, error) {
	if !w.sent {
		w.WriteHeader(http.StatusOK)
	}
	if w.flushErr != nil {
		return 0, w.flushErr
	}
	if w.compressor == nil {
		return w.ResponseWriter.Write(p)
	}
	n, err := w.compressor.Write(p)
	w.input += int64(n)
	return n, err
}
func (w *compressedStream) Flush() {
	if w.compressor != nil && w.flushErr == nil {
		w.flushErr = w.compressor.Flush()
	}
	if f, ok := w.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}
func (w *compressedStream) finish() {
	if w.compressor == nil {
		return
	}
	err := w.compressor.Close()
	w.compressor = nil
	if err == nil && w.flushErr == nil && w.stats != nil {
		w.stats.stream.Add(w.input - w.output)
	}
}
