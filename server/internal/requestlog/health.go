package requestlog

import (
	"context"
	"log/slog"
	"strings"
	"sync"
	"time"

	"omnigate/internal/platform/db"
	"omnigate/internal/protocol"
)

// Model health covers the last HealthWindow in buckets of HealthBucket.
const (
	HealthWindow = 2 * time.Hour
	HealthBucket = 5 * time.Minute

	healthBuckets = int(HealthWindow / HealthBucket)
	// healthTTL is how long a snapshot is served before it is refreshed.
	healthTTL = time.Minute
	// healthSettle is how long after its end a bucket is still read again:
	// requests are logged when they finish but counted when they started.
	healthSettle = 15 * time.Minute
	// healthRetry delays the next attempt after a failed refresh, and
	// healthMaxStale is the oldest snapshot served meanwhile.
	healthRetry    = 15 * time.Second
	healthMaxStale = 10 * time.Minute
)

// platformFailures are the error classes the platform side is responsible
// for. Everything else (invalid requests, quotas, rate limits of the user,
// client hang-ups) says nothing about a model's availability.
var platformFailures = "'" + strings.Join([]string{protocol.ErrUpstreamRateLimited, protocol.ErrUpstreamAuth, protocol.ErrUpstreamUnavailable,
	protocol.ErrUpstreamTimeout, protocol.ErrUpstreamInvalid, protocol.ErrModelNotFound, protocol.ErrPluginError, protocol.ErrInternal}, "', '") + "'"

var (
	healthOK = "(status_code BETWEEN 200 AND 399 AND error_class IS NULL)"
	// An in-band stream error is logged with status 200 and its class.
	healthFailed = "(status_code BETWEEN 500 AND 599 OR error_class IN (" + platformFailures + "))"
	// Only streams have a first token; estimated usage is not a measurement.
	healthTTFT = "(" + healthOK + " AND stream AND ttft_ms >= 0)"
	healthTPS  = "(" + healthTTFT + " AND NOT usage_estimated AND output_tokens > 0 AND duration_ms > ttft_ms)"

	// healthSQL counts one bucket by the model that served the request. Only
	// requests handled by platform channels count, plus those refused because
	// every channel was cooling down (503 before any channel was tried).
	// Lookups of asynchronous tasks (GET) are not model calls.
	healthSQL = `SELECT COALESCE(served_model, model),
		count(*) FILTER (WHERE ` + healthOK + `), count(*) FILTER (WHERE ` + healthFailed + `),
		count(*) FILTER (WHERE ` + healthTTFT + `), coalesce(sum(ttft_ms) FILTER (WHERE ` + healthTTFT + `), 0),
		coalesce(sum(output_tokens) FILTER (WHERE ` + healthTPS + `), 0), coalesce(sum(duration_ms - ttft_ms) FILTER (WHERE ` + healthTPS + `), 0)
		FROM request_logs WHERE started_at >= $1 AND started_at < $2 AND ` + "inbound NOT LIKE 'gateway.%'" + ` AND request_method <> 'GET'
		AND (channel_tier = 'platform' OR (channel_tier IS NULL AND status_code = 503 AND error_class = '` + protocol.ErrUpstreamUnavailable + `'))
		GROUP BY COALESCE(served_model, model)`
)

// HealthStats are the measurements of a model in some period; a nil field has
// no measurement.
type HealthStats struct {
	// Availability is successes ÷ (successes + platform-side failures).
	Availability *float64 `json:"availability"`
	// TTFTMs is the mean time to first token of successful streams.
	TTFTMs *float64 `json:"ttftMs"`
	// TokensPerSecond is output tokens ÷ generation time after the first token.
	TokensPerSecond *float64 `json:"tokensPerSecond"`
}

// ModelHealth is a model's health over the window and per bucket (oldest
// first; nil = no requests). Request counts are never exposed.
type ModelHealth struct {
	HealthStats
	Buckets []*HealthStats `json:"buckets"`
}

// HealthSnapshot is the health of every model with platform requests.
type HealthSnapshot struct {
	From      time.Time
	UpdatedAt time.Time
	Models    map[string]*ModelHealth
}

// Empty is the health of a model without requests in the window.
func (s *HealthSnapshot) Empty() *ModelHealth {
	return &ModelHealth{Buckets: make([]*HealthStats, healthBuckets)}
}

type healthCounts struct{ ok, failed, ttftN, ttftMs, tokens, genMs int64 }

func (c *healthCounts) add(o healthCounts) {
	c.ok, c.failed = c.ok+o.ok, c.failed+o.failed
	c.ttftN, c.ttftMs = c.ttftN+o.ttftN, c.ttftMs+o.ttftMs
	c.tokens, c.genMs = c.tokens+o.tokens, c.genMs+o.genMs
}

func (c healthCounts) stats() HealthStats {
	s := HealthStats{Availability: ratio(c.ok, c.ok+c.failed), TTFTMs: ratio(c.ttftMs, c.ttftN)}
	if v := ratio(1000*c.tokens, c.genMs); v != nil && c.tokens > 0 {
		s.TokensPerSecond = v
	}
	return s
}

type healthBucket struct {
	readAt time.Time
	models map[string]healthCounts
}

// Health keeps the recent health of every model in memory. A refresh reads
// only buckets that may still have changed, so the whole window is scanned
// once per process; without viewers nothing is read at all.
type Health struct {
	pool *db.DB
	log  *slog.Logger
	// Now is the clock (tests).
	Now func() time.Time

	refresh sync.Mutex // held while reading; guards buckets and nextTry
	buckets map[time.Time]healthBucket
	nextTry time.Time

	mu   sync.RWMutex
	snap *HealthSnapshot
}

func NewHealth(pool *db.DB, log *slog.Logger) *Health {
	return &Health{pool: pool, log: log, Now: time.Now, buckets: map[time.Time]healthBucket{}}
}

func (h *Health) current() *HealthSnapshot {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return h.snap
}

// Snapshot returns the current health, refreshing it when it is older than a
// minute. One caller refreshes; others get the previous snapshot meanwhile. It
// returns nil when the statistics are unavailable.
func (h *Health) Snapshot(ctx context.Context) *HealthSnapshot {
	now := h.Now().UTC()
	fresh := func(s *HealthSnapshot, d time.Duration) bool { return s != nil && now.Sub(s.UpdatedAt) < d }
	s := h.current()
	if fresh(s, healthTTL) {
		return s
	}
	if fresh(s, healthMaxStale) {
		if !h.refresh.TryLock() {
			return s
		}
	} else {
		h.refresh.Lock()
	}
	defer h.refresh.Unlock()
	s = h.current() // another caller may have refreshed meanwhile
	if !fresh(s, healthTTL) && !now.Before(h.nextTry) {
		// A visitor who leaves must not abort the refresh for the others.
		rctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), 10*time.Second)
		defer cancel()
		next, err := h.read(rctx, now)
		if err == nil {
			h.mu.Lock()
			h.snap = next
			h.mu.Unlock()
			return next
		}
		h.nextTry = now.Add(healthRetry)
		h.log.Warn("model health refresh failed", "err", err)
	}
	if fresh(s, healthMaxStale) {
		return s
	}
	return nil
}

// read brings the buckets up to date and builds a snapshot.
func (h *Health) read(ctx context.Context, now time.Time) (*HealthSnapshot, error) {
	from := now.Truncate(HealthBucket).Add(HealthBucket - HealthWindow)
	for start := range h.buckets {
		if start.Before(from) {
			delete(h.buckets, start)
		}
	}
	snap := &HealthSnapshot{From: from, UpdatedAt: now, Models: map[string]*ModelHealth{}}
	totals := map[string]*healthCounts{}
	for i := range healthBuckets {
		start := from.Add(time.Duration(i) * HealthBucket)
		end := start.Add(HealthBucket)
		b, ok := h.buckets[start]
		if !ok || b.readAt.Before(end.Add(healthSettle)) {
			models, err := h.readBucket(ctx, start, end)
			if err != nil {
				return nil, err
			}
			b = healthBucket{readAt: now, models: models}
			h.buckets[start] = b
		}
		for model, c := range b.models {
			if c.ok+c.failed == 0 {
				continue
			}
			if totals[model] == nil {
				totals[model], snap.Models[model] = &healthCounts{}, snap.Empty()
			}
			totals[model].add(c)
			st := c.stats()
			snap.Models[model].Buckets[i] = &st
		}
	}
	for model, c := range totals {
		snap.Models[model].HealthStats = c.stats()
	}
	return snap, nil
}

func (h *Health) readBucket(ctx context.Context, from, to time.Time) (map[string]healthCounts, error) {
	rows, err := h.pool.Query(ctx, healthSQL, from, to)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]healthCounts{}
	for rows.Next() {
		var model string
		var c healthCounts
		if err := rows.Scan(&model, &c.ok, &c.failed, &c.ttftN, &c.ttftMs, &c.tokens, &c.genMs); err != nil {
			return nil, err
		}
		out[model] = c
	}
	return out, rows.Err()
}
