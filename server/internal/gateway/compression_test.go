package gateway

import (
	"bytes"
	"compress/gzip"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestEdgeGzipBodies(t *testing.T) {
	raw := bytes.Repeat([]byte("input text for model\n"), 4096)
	var stats compressionStats
	req := httptest.NewRequest("POST", "/", bytes.NewReader(raw))
	gzipUpstream(req, raw, &stats)
	data, err := io.ReadAll(req.Body)
	if err != nil || req.Header.Get("Content-Encoding") != "gzip" || len(data) >= len(raw) || int64(len(data)) != req.ContentLength {
		t.Fatal(err, len(data))
	}
	saved := int64(len(raw) - len(data))
	if stats.upstream.Load() != saved {
		t.Fatal("upstream counter")
	}
	t.Logf("input %d gzip %d saved %d", len(raw), len(data), saved)
	decode := func(b []byte, max int64) ([]byte, error) {
		r := httptest.NewRequest("POST", "/", bytes.NewReader(b))
		r.Header.Set("Content-Encoding", "gzip")
		decoded, err := readJSONBody(httptest.NewRecorder(), r, max, &stats, &bodyLease{})
		if err == nil && (r.ContentLength != int64(len(decoded)) || r.Header.Get("Content-Encoding") != "") {
			t.Fatal("stale encoding")
		}
		return decoded, err
	}
	decoded, err := decode(data, int64(len(raw)))
	if err != nil || !bytes.Equal(raw, decoded) || stats.client.Load() != saved {
		t.Fatal(err)
	}
	var large *http.MaxBytesError
	if _, err = decode(data, 4096); !errors.As(err, &large) {
		t.Fatalf("oversize: %v", err)
	}
	if _, err = decode(data[:len(data)-3], int64(len(raw))); !errors.Is(err, errEncoding) {
		t.Fatalf("truncated: %v", err)
	}
	if stats.client.Load() != saved {
		t.Fatal("invalid input counted")
	}
}

func TestEdgeStreamGzip(t *testing.T) {
	for _, tc := range []struct {
		header string
		gzip   bool
	}{{"br, gzip", true}, {"gzip;q=0, *;q=1", false}, {"", false}, {"gzip;q=0.5", true}} {
		var stats compressionStats
		dst := httptest.NewRecorder()
		h := http.Header{"Accept-Encoding": {tc.header}}
		w := &compressedStream{ResponseWriter: dst, enabled: acceptsGzip(h), stats: &stats}
		w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
		first := "data: first\n\n"
		_, _ = io.WriteString(w, first)
		w.Flush()
		if !dst.Flushed || (dst.Header().Get("Content-Encoding") == "gzip") != tc.gzip {
			t.Fatal(tc.header)
		}
		if tc.gzip {
			gz, err := gzip.NewReader(bytes.NewReader(dst.Body.Bytes()))
			if err != nil {
				t.Fatal(err)
			}
			b := make([]byte, len(first))
			if _, err = io.ReadFull(gz, b); err != nil || string(b) != first {
				t.Fatalf("delayed first event: %v", err)
			}
			gz.Close()
		}
		last := strings.Repeat("data: more\n\n", 200)
		_, _ = io.WriteString(w, last)
		w.Flush()
		w.finish()
		w.finish()
		data := dst.Body.Bytes()
		if stats.stream.Load() != int64(len(first+last)-len(data)) {
			t.Fatal("wrong stream savings")
		}
		if tc.gzip {
			gz, err := gzip.NewReader(bytes.NewReader(data))
			if err != nil {
				t.Fatal(err)
			}
			data, err = io.ReadAll(gz)
			if err != nil {
				t.Fatal(err)
			}
			gz.Close()
		}
		if string(data) != first+last {
			t.Fatal("stream corrupted")
		}
	}
}

func TestEdgeTraffic(t *testing.T) {
	at := time.Now()
	prev, ok := interfaceBytes(strings.NewReader(" lo: 999 0 0 0 0 0 0 0 999\n eth0: 123 0 0 0 0 0 0 0 456\n"), at)
	if !ok || prev.rx != 123 || prev.tx != 456 {
		t.Fatal(prev)
	}
	m := edgeMeter{started: at}
	m.rates.Store(rateSince(prev, netSample{at.Add(5 * time.Second), 623, 1456}))
	m.stream.Add(-17)
	m.upstream.Add(99)
	h := http.Header{}
	m.report(h, "test", "nonce")
	v := readTraffic(h, "test", "nonce")
	if v == nil || v.Rates == nil || v.Rates.Upload != 200 || v.Rates.Download != 100 || v.Stream != -17 || v.Upstream != 99 {
		t.Fatal(v)
	}
	if readTraffic(h, "test", "another") != nil {
		t.Fatal("replayed stats")
	}
	h.Set("X-Edge-Traffic", "broken")
	if readTraffic(h, "test", "nonce") != nil {
		t.Fatal("altered stats")
	}
}

func TestLargeJSONAdmission(t *testing.T) {
	if edgeMax != 64<<20 {
		t.Fatal("unexpected edge limit")
	}
	var a, b, c bodyLease
	defer a.release()
	defer b.release()
	defer c.release()
	if a.admit(largeThreshold+1) != nil || b.admit(largeThreshold+1) != nil {
		t.Fatal("missing slot")
	}
	if c.admit(largeThreshold) != nil || c.held {
		t.Fatal("small upload consumed slot")
	}
	if err := c.admit(largeThreshold + 1); !errors.Is(err, errLargeBusy) {
		t.Fatal("missing concurrency guard")
	}
	a.release()
	if c.admit(largeThreshold+1) != nil {
		t.Fatal("leaked slot")
	}
	r := httptest.NewRequest("POST", "/", nil)
	r.ContentLength = edgeMax + 1
	if _, err := readJSONBody(httptest.NewRecorder(), r, edgeMax, nil, &a); !errors.As(err, new(*http.MaxBytesError)) {
		t.Fatalf("expected size check before admission: %v", err)
	}
}

func TestMultimodalUploadAboveOldLimit(t *testing.T) {
	if testing.Short() {
		t.Skip("large upload")
	}
	const prefix = `{"model":"m","input":[{"role":"user","content":[{"type":"input_image","image_url":"data:image/png;base64,`
	const suffix = `"}]}]}`
	// Opaque synthetic base64 for transport testing. No upstream is contacted.
	data := bytes.Repeat([]byte{'A'}, 33<<20)
	for _, enc := range []string{"identity", "gzip"} {
		t.Run(enc, func(t *testing.T) {
			var lease bodyLease
			defer lease.release()
			var src io.Reader = io.MultiReader(strings.NewReader(prefix), bytes.NewReader(data), strings.NewReader(suffix))
			size := int64(len(prefix) + len(data) + len(suffix))
			if enc == "gzip" {
				var buf bytes.Buffer
				z, _ := gzip.NewWriterLevel(&buf, gzip.BestSpeed)
				if _, err := io.Copy(z, src); err != nil {
					t.Fatal(err)
				}
				if err := z.Close(); err != nil {
					t.Fatal(err)
				}
				src = &buf
			}
			req := httptest.NewRequest("POST", "/v1/responses", src)
			if enc == "identity" {
				req.ContentLength = size
			}
			req.Header.Set("Content-Encoding", enc)
			body, _, err := readEdgeUpload(httptest.NewRecorder(), req, nil, &lease)
			if err != nil || !lease.held || int64(len(body)) != size || !bytes.Equal(body[len(prefix):len(body)-len(suffix)], data) {
				t.Fatalf("size %d err %v", len(body), err)
			}
		})
	}
}
