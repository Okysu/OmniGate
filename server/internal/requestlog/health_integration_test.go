package requestlog_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"math"
	"testing"
	"time"

	"github.com/google/uuid"

	"omnigate/internal/platform/db/dbtest"
	"omnigate/internal/protocol"
	"omnigate/internal/requestlog"
)

func TestModelHealth(t *testing.T) {
	d := dbtest.Open(t)
	ctx := context.Background()
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	w := requestlog.NewWriter(d, log)
	now := time.Now().UTC().Truncate(requestlog.HealthBucket).Add(2 * time.Minute)
	add := func(ago time.Duration, mod func(*requestlog.Entry)) {
		t.Helper()
		ttft := int64(1000)
		e := &requestlog.Entry{ID: uuid.New(), RequestID: uuid.NewString(), StartedAt: now.Add(-ago), Method: "POST", Inbound: "openai.chat",
			Model: "m", ChannelTier: "platform", StatusCode: 200, Stream: true, TTFTMs: &ttft, DurationMs: 3000, Usage: protocol.Usage{Output: 100}}
		if mod != nil {
			mod(e)
		}
		w.Add(e)
	}
	class := func(status int, c string) func(*requestlog.Entry) {
		return func(e *requestlog.Entry) { e.StatusCode, e.ErrorClass = status, &c }
	}
	flush := func() {
		t.Helper()
		if err := w.Flush(ctx); err != nil {
			t.Fatal(err)
		}
	}

	add(0, nil)
	add(0, func(e *requestlog.Entry) { v := int64(2000); e.TTFTMs, e.DurationMs, e.Usage.Output = &v, 8000, 300 })
	add(0, class(200, protocol.ErrUpstreamInvalid)) // broke mid-stream
	add(0, class(429, protocol.ErrUpstreamRateLimited))
	// Every circuit open: no channel was tried.
	add(0, func(e *requestlog.Entry) { class(503, protocol.ErrUpstreamUnavailable)(e); e.ChannelTier = "" })
	// Not the platform's doing.
	add(0, class(400, protocol.ErrInvalidRequest))
	add(0, class(429, protocol.ErrQuotaExhausted))
	add(0, class(499, protocol.ErrClientClosed))
	add(0, func(e *requestlog.Entry) { class(404, protocol.ErrModelNotFound)(e); e.ChannelTier = "" })
	// Not platform channels.
	for _, tier := range []string{"own", "shared"} {
		add(0, func(e *requestlog.Entry) { class(502, protocol.ErrUpstreamUnavailable)(e); e.ChannelTier = tier })
		add(0, func(e *requestlog.Entry) { e.ChannelTier = tier; e.Usage.Output = 99999 })
	}
	add(0, func(e *requestlog.Entry) { e.Method = "GET" }) // task lookup
	// Not measurable: available, but without first token or speed.
	add(30*time.Minute, func(e *requestlog.Entry) { e.Stream = false })
	add(3*time.Hour, class(500, protocol.ErrInternal)) // outside the window
	add(0, func(e *requestlog.Entry) { e.Model, e.ServedModel = "alias", "target" })
	flush()

	h := requestlog.NewHealth(d, log)
	h.Now = func() time.Time { return now }
	near := func(name string, got *float64, want float64) {
		t.Helper()
		if got == nil || math.Abs(*got-want) > 1e-9 {
			t.Errorf("%s = %v, want %v", name, got, want)
		}
	}
	s := h.Snapshot(ctx)
	if s == nil || s.Models["m"] == nil || s.Models["target"] == nil || s.Models["alias"] != nil {
		t.Fatalf("snapshot = %+v", s)
	}
	m := s.Models["m"]
	if len(m.Buckets) != 24 || !s.From.Equal(now.Truncate(requestlog.HealthBucket).Add(-115*time.Minute)) {
		t.Fatalf("window = %v, %d buckets", s.From, len(m.Buckets))
	}
	last, older := m.Buckets[23], m.Buckets[17]
	if last == nil || older == nil || m.Buckets[0] != nil {
		t.Fatalf("buckets = %v", m.Buckets)
	}
	near("availability", last.Availability, 2.0/5)
	near("ttft", last.TTFTMs, 1500)
	near("speed", last.TokensPerSecond, 50) // 400 tokens in 2 s + 6 s
	near("window availability", m.Availability, 3.0/6)
	near("older availability", older.Availability, 1)
	if older.TTFTMs != nil || older.TokensPerSecond != nil {
		t.Errorf("unmeasured bucket = %+v", older)
	}

	// Within a minute the snapshot is reused; afterwards only recent buckets
	// are read again.
	add(0, nil)
	add(30*time.Minute, class(500, protocol.ErrInternal))
	flush()
	if h.Snapshot(ctx) != s {
		t.Error("snapshot not reused within a minute")
	}
	now = now.Add(61 * time.Second)
	m = h.Snapshot(ctx).Models["m"]
	near("refreshed", m.Buckets[23].Availability, 3.0/6)
	near("settled bucket kept", m.Buckets[17].Availability, 1)

	// After a pause without viewers the buckets in between are read.
	now = now.Add(20 * time.Minute)
	add(10*time.Minute, func(e *requestlog.Entry) { e.Model = "late" })
	flush()
	if s = h.Snapshot(ctx); s.Models["late"] == nil || s.Models["late"].Buckets[21] == nil {
		t.Errorf("bucket after a pause missing: %+v", s.Models["late"])
	}
}

func TestModelHealthWithoutDatabase(t *testing.T) {
	d := dbtest.Open(t)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	now := time.Now().UTC()
	h := requestlog.NewHealth(d, log)
	h.Now = func() time.Time { return now }
	first := h.Snapshot(context.Background())
	if first == nil {
		t.Fatal("no snapshot")
	}
	if _, err := d.Exec(context.Background(), "ALTER TABLE request_logs RENAME TO request_logs_gone"); err != nil {
		t.Fatal(errors.Join(errors.New("rename"), err))
	}
	now = now.Add(2 * time.Minute)
	if h.Snapshot(context.Background()) != first {
		t.Error("a failed refresh must serve the previous snapshot")
	}
	now = now.Add(10 * time.Minute)
	if h.Snapshot(context.Background()) != nil {
		t.Error("an outdated snapshot must not be served")
	}
}
