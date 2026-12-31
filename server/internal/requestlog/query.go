package requestlog

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"omnigate/internal/affinity"
	"omnigate/internal/apperr"
	"omnigate/internal/auth"
	"omnigate/internal/authz"
	"omnigate/internal/clientdetect"
	"omnigate/internal/money"
	"omnigate/internal/platform/db"
	"omnigate/internal/platform/httpx"
)

type Handler struct{ pool *db.DB }

func NewHandler(pool *db.DB) *Handler { return &Handler{pool: pool} }

func (h *Handler) Routes(r chi.Router) {
	r.With(auth.Require(authz.StatsOwn)).Get("/logs", h.list)
	r.With(auth.Require(authz.StatsOwn)).Get("/logs/channels", h.logChannels)
	r.With(auth.Require(authz.StatsOwn)).Get("/stats/summary", h.summary)
	r.With(auth.Require(authz.StatsOwn)).Get("/stats/usage", h.usage)
	r.With(auth.Require(authz.StatsOwn)).Get("/stats/report", h.annualReport)
	r.With(auth.Require(authz.StatsOwn)).Get("/clients", h.clients)
	r.With(auth.Require(authz.StatsOwn)).Get("/stats/keys/{id}/usage", h.keyUsage)
}

// clients lists the known client ids (phase13-api.md §1): values of the
// request log client filter and of affinity rules' client_include.
func (h *Handler) clients(w http.ResponseWriter, _ *http.Request) {
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": clientdetect.Known})
}

type filter struct {
	from, to time.Time
	where    []string
	args     []any
	seeAll   bool
}

func (f *filter) add(cond string, v any) {
	f.args = append(f.args, v)
	f.where = append(f.where, strings.ReplaceAll(cond, "?", "$"+strconv.Itoa(len(f.args))))
}

func (f *filter) sql() string { return " WHERE " + strings.Join(f.where, " AND ") }

// parseFilter applies time range and visibility. Users without stats.all only
// see their own requests; userId is honoured only with stats.all.
func (h *Handler) parseFilter(r *http.Request, maxDays int) (*filter, error) {
	p := auth.PrincipalFrom(r.Context())
	q := r.URL.Query()
	f := &filter{to: time.Now().UTC(), seeAll: p.Can(authz.StatsAll)}
	f.from = f.to.AddDate(0, 0, -7)
	for name, dst := range map[string]*time.Time{"from": &f.from, "to": &f.to} {
		if v := q.Get(name); v != "" {
			t, err := time.Parse(time.RFC3339, v)
			if err != nil {
				return nil, apperr.Validation(name+" 必须是 RFC 3339 时间", nil)
			}
			*dst = t.UTC()
		}
	}
	if !f.from.Before(f.to) || f.to.Sub(f.from) > time.Duration(maxDays)*24*time.Hour {
		return nil, apperr.Validation("时间范围无效（最长 "+strconv.Itoa(maxDays)+" 天）", nil)
	}
	f.add("l.started_at >= ?", f.from)
	// On coarse clocks, a just-written log can have exactly the current timestamp.
	if q.Get("to") == "" {
		f.add("l.started_at <= ?", f.to)
	} else {
		f.add("l.started_at < ?", f.to)
	}
	if f.seeAll {
		if v := q.Get("userId"); v != "" {
			id, err := uuid.Parse(v)
			if err != nil {
				return nil, apperr.Validation("userId 不是合法的 UUID", nil)
			}
			f.add("l.user_id = ?", id)
		}
	} else {
		f.add("l.user_id = ?", p.UserID)
	}
	if v := q.Get("keyId"); v != "" {
		id, err := uuid.Parse(v)
		if err != nil {
			return nil, apperr.Validation("keyId 不是合法的 UUID", nil)
		}
		f.add("l.key_id = ?", id)
	}
	if v := q.Get("model"); v != "" {
		f.add("l.model = ?", v)
	}
	// Session affinity outcome (phase12-api.md §4): one outcome, or "any"
	// for every request an affinity rule applied to.
	switch v := q.Get("affinity"); {
	case v == "":
	case v == "any":
		f.where = append(f.where, "l.affinity IS NOT NULL")
	case slices.Contains(affinity.Outcomes, v):
		f.add("l.affinity = ?", v)
	default:
		return nil, apperr.Validation("affinity 只能是 any、"+strings.Join(affinity.Outcomes, "、"), nil)
	}
	// Detected client (phase13-api.md §3); rows logged before detection
	// existed (NULL) count as unknown.
	switch v := q.Get("client"); {
	case v == "":
	case v == clientdetect.Unknown:
		f.add("(l.client = ? OR l.client IS NULL)", v)
	case clientdetect.IsKnown(v):
		f.add("l.client = ?", v)
	default:
		return nil, apperr.Validation("client 不是已知的客户端标识（可选值见 GET /api/clients）", nil)
	}
	// Request kind: model requests go through the inference pipeline; other
	// gateway requests (model lists, unknown endpoints, protocol rejections)
	// are logged as gateway.*.
	switch q.Get("kind") {
	case "", "all":
	case "model":
		f.where = append(f.where, modelRequest)
	case "other":
		f.where = append(f.where, "NOT "+modelRequest)
	default:
		return nil, apperr.Validation("kind 只能是 all、model、other", nil)
	}
	switch q.Get("status") {
	case "success":
		f.where = append(f.where, "l.status_code < 400")
	case "error":
		f.where = append(f.where, "l.status_code BETWEEN 500 AND 599")
	case "rejected":
		f.where = append(f.where, "l.status_code BETWEEN 400 AND 499")
	}
	return f, f.extra(r, h.pool.Dialect())
}

// modelRequest matches requests that entered the inference pipeline.
const modelRequest = "l.inbound NOT LIKE 'gateway.%'"

type logUsage struct {
	Input      int64 `json:"input"`
	Output     int64 `json:"output"`
	CacheRead  int64 `json:"cacheRead"`
	CacheWrite int64 `json:"cacheWrite"`
	Reasoning  int64 `json:"reasoning"`
	Estimated  bool  `json:"estimated"`
	// ImageInputTokens is the image part of Input (image endpoints; phase7-api.md §1.1).
	ImageInputTokens int64 `json:"imageInputTokens"`
	// AudioInputTokens / AudioOutputTokens are the audio parts of Input /
	// Output; InputCharacters is the billed input size of a speech request
	// (audio endpoints; phase9-api.md §1.1).
	AudioInputTokens  int64 `json:"audioInputTokens"`
	AudioOutputTokens int64 `json:"audioOutputTokens"`
	InputCharacters   int64 `json:"inputCharacters"`
}

type userRef struct {
	ID          uuid.UUID `json:"id"`
	DisplayName string    `json:"displayName"`
}

type logView struct {
	ID              uuid.UUID       `json:"id"`
	RequestID       string          `json:"requestId"`
	StartedAt       time.Time       `json:"startedAt"`
	User            *userRef        `json:"user"`
	KeyID           *uuid.UUID      `json:"keyId"`
	KeyName         *string         `json:"keyName"`
	Inbound         string          `json:"inbound"`
	Model           string          `json:"model"`
	ServedModel     string          `json:"servedModel"`
	ChannelID       *uuid.UUID      `json:"channelId"`
	ChannelName     *string         `json:"channelName"`
	UpstreamModel   *string         `json:"upstreamModel"`
	Stream          bool            `json:"stream"`
	StatusCode      int             `json:"statusCode"`
	ErrorClass      *string         `json:"errorClass"`
	ErrorMessage    *string         `json:"errorMessage"`
	Attempts        int             `json:"attempts"`
	FirstByteTiming json.RawMessage `json:"timing,omitempty"`
	FallbackPath    json.RawMessage `json:"fallbackPath"`
	TTFTMs          *int64          `json:"ttftMs"`
	DurationMs      int64           `json:"durationMs"`
	Usage           logUsage        `json:"usage"`
	Cost            *string         `json:"cost"`
	Charge          string          `json:"charge"`
	SubscriptionID  *uuid.UUID      `json:"subscriptionId"`
	QuotaCharge     string          `json:"quotaCharge"`
	// ChannelTier: own | shared | platform (null: no channel attempted, or
	// logged before tiers existed). Own/shared requests have no cost.
	ChannelTier *string `json:"channelTier"`
	// ImageCount is the number of output images (image endpoints; 0 otherwise).
	ImageCount int64 `json:"imageCount"`
	// PriceMultiplier is the effective multiplier (group × schedule) of a
	// priced platform request (phase8-api.md §1.1); null otherwise.
	PriceMultiplier *string `json:"priceMultiplier"`
	// PriceTier is the aboveInputTokens of the context-length tier the sell
	// price applied (phase10-api.md §1); null = base prices or not priced.
	PriceTier *int64 `json:"priceTier"`
	// AudioSeconds is the billed duration of the input audio (audio
	// endpoints; 0 otherwise). UsageEstimated mirrors usage.estimated: the
	// usage was estimated — for audio requests, the upstream reported no
	// usage and only perRequest was charged (phase9-api.md §1.1).
	AudioSeconds   int64 `json:"audioSeconds"`
	UsageEstimated bool  `json:"usageEstimated"`
	// Affinity is the session affinity outcome and AffinityRule the applying
	// rule (phase12-api.md §4); null when no rule applied.
	Affinity     *string `json:"affinity"`
	AffinityRule *string `json:"affinityRule"`
	// Client is the detected client (phase13-api.md §3); rows logged before
	// detection existed read as unknown.
	Client clientRef `json:"client"`
	// CompatWarnings lists the fields protocol conversion dropped or could
	// not convert (comma-separated); null = none.
	CompatWarnings *string `json:"compatWarnings"`
	Method         string  `json:"method"`
	Path           string  `json:"path"`
}

// clientRef is a logged client: id, display name and version (null = not
// parsed).
type clientRef struct {
	ID      string  `json:"id"`
	Name    string  `json:"name"`
	Version *string `json:"version"`
}

func (h *Handler) list(w http.ResponseWriter, r *http.Request) {
	f, err := h.parseFilter(r, 92)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	pg := httpx.ParsePage(r)
	ctx := r.Context()
	var total int
	var ttft95, tps95 *float64
	dl := h.pool.Dialect()
	if err := h.pool.QueryRow(ctx, "SELECT count(*),"+dl.Percentile(.95, ttftExpr)+","+dl.Percentile(.95, tpsExpr)+" FROM request_logs l"+f.sql(), f.args...).Scan(&total, &ttft95, &tps95); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	args := append(f.args, pg.PageSize, pg.Offset())
	rows, err := h.pool.Query(ctx, `SELECT l.id, l.request_id, l.started_at, l.user_id, u.display_name, l.key_id, l.key_name, l.inbound,
		l.model, l.channel_id, l.channel_name, l.upstream_model, l.stream, l.status_code, l.error_class, l.error_message, l.attempts,
		l.fallback_path, l.ttft_ms, l.duration_ms, l.input_tokens, l.output_tokens, l.cache_read_tokens, l.cache_write_tokens,
		l.reasoning_tokens, l.usage_estimated, l.cost_nano, l.charge_nano, l.subscription_id, l.quota_charge_nano,
		COALESCE(l.served_model, l.model), l.channel_tier, l.image_count, l.image_input_tokens, l.price_multiplier,
		l.audio_seconds, l.audio_input_tokens, l.audio_output_tokens, l.input_characters, l.price_tier, l.affinity, l.affinity_rule,
		l.client, l.client_version, l.compat_warnings, l.request_method, l.request_path, l.first_byte_timing
		FROM request_logs l LEFT JOIN users u ON u.id = l.user_id`+f.sql()+
		` ORDER BY l.started_at DESC, l.id DESC LIMIT $`+strconv.Itoa(len(args)-1)+` OFFSET $`+strconv.Itoa(len(args)), args...)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	defer rows.Close()
	items := []logView{}
	for rows.Next() {
		var v logView
		var uid *uuid.UUID
		var uname *string
		var timing *string
		var ttft *int32
		var dur int32
		var cost, charge, quota int64
		var client, clientVersion *string
		if err := rows.Scan(&v.ID, &v.RequestID, &v.StartedAt, &uid, &uname, &v.KeyID, &v.KeyName, &v.Inbound, &v.Model, &v.ChannelID,
			&v.ChannelName, &v.UpstreamModel, &v.Stream, &v.StatusCode, &v.ErrorClass, &v.ErrorMessage, &v.Attempts, &v.FallbackPath,
			&ttft, &dur, &v.Usage.Input, &v.Usage.Output, &v.Usage.CacheRead, &v.Usage.CacheWrite, &v.Usage.Reasoning,
			&v.Usage.Estimated, &cost, &charge, &v.SubscriptionID, &quota, &v.ServedModel, &v.ChannelTier, &v.ImageCount,
			&v.Usage.ImageInputTokens, &v.PriceMultiplier, &v.AudioSeconds, &v.Usage.AudioInputTokens, &v.Usage.AudioOutputTokens,
			&v.Usage.InputCharacters, &v.PriceTier, &v.Affinity, &v.AffinityRule, &client, &clientVersion, &v.CompatWarnings, &v.Method, &v.Path, &timing); err != nil {
			httpx.WriteError(w, r, err)
			return
		}
		if uid != nil {
			v.User = &userRef{ID: *uid}
			if uname != nil {
				v.User.DisplayName = *uname
			}
		}
		if timing != nil {
			v.FirstByteTiming = json.RawMessage(*timing)
		}
		if ttft != nil {
			t := int64(*ttft)
			v.TTFTMs = &t
		}
		v.Client = clientOf(client, clientVersion)
		v.DurationMs = int64(dur)
		v.UsageEstimated = v.Usage.Estimated
		v.Charge = money.Amount(charge).String()
		v.QuotaCharge = money.Amount(quota).String()
		if f.seeAll && (v.ChannelTier == nil || *v.ChannelTier == "platform") {
			c := money.Amount(cost).String()
			v.Cost = &c
		}
		items = append(items, v)
	}
	if err := rows.Err(); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": items, "total": total, "page": pg.Page, "pageSize": pg.PageSize, "ttftP95Ms": ttft95, "tpsP95": tps95})
}

// numericString converts a NUMERIC sum of nano units (which may exceed int64)
// into a decimal string in currency units without floating point.
func numericString(s *string) string {
	if s == nil || *s == "" {
		return "0"
	}
	digits, neg := strings.TrimPrefix(*s, "-"), strings.HasPrefix(*s, "-")
	if strings.ContainsFunc(digits, func(r rune) bool { return r < '0' || r > '9' }) {
		return "0"
	}
	for len(digits) <= money.Scale {
		digits = "0" + digits
	}
	intPart, frac := digits[:len(digits)-money.Scale], strings.TrimRight(digits[len(digits)-money.Scale:], "0")
	out := intPart
	if frac != "" {
		out += "." + frac
	}
	if neg && out != "0" {
		out = "-" + out
	}
	return out
}

// clientOf is the API form of a logged client (NULL = unknown).
func clientOf(id, version *string) clientRef {
	c := clientRef{ID: clientdetect.Unknown, Version: version}
	if id != nil && *id != "" {
		c.ID = *id
	}
	c.Name = clientdetect.Name(c.ID)
	return c
}

// boundOutcomes are the affinity outcomes of requests whose session already
// had a binding: the denominator of the affinity hit rate, hit ÷ bound
// (phase12-api.md §6).
var boundOutcomes = "'" + strings.Join([]string{affinity.OutcomeHit, affinity.OutcomeRebound, affinity.OutcomeFailover,
	affinity.OutcomeBroken, affinity.OutcomeStrictFailed}, "', '") + "'"

// ratio is n ÷ d, nil when d is 0.
func ratio(n, d int64) *float64 {
	if d <= 0 {
		return nil
	}
	r := float64(n) / float64(d)
	return &r
}

// byClient is the per-client breakdown of the summary (phase13-api.md §4):
// requests, errors, prompt / output tokens, cache hit rate, affinity hit rate
// and charge per detected client; rows logged before detection existed
// (NULL) count as unknown.
func (h *Handler) byClient(ctx context.Context, where string, args []any) ([]map[string]any, error) {
	const client = "COALESCE(l.client, '" + clientdetect.Unknown + "')"
	rows, err := h.pool.Query(ctx, `SELECT `+client+`, count(*), count(*) FILTER (WHERE status_code BETWEEN 500 AND 599), count(*) FILTER (WHERE status_code BETWEEN 400 AND 499),
		coalesce(sum(input_tokens + cache_read_tokens + cache_write_tokens), 0), coalesce(sum(output_tokens), 0),
		coalesce(sum(cache_read_tokens), 0), coalesce(sum(cache_write_tokens), 0),
		count(*) FILTER (WHERE affinity = '`+affinity.OutcomeHit+`'), count(*) FILTER (WHERE affinity IN (`+boundOutcomes+`)),
		`+h.pool.Dialect().SumText("charge_nano")+`
		FROM request_logs l`+where+` GROUP BY `+client+` ORDER BY count(*) DESC, `+client, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []map[string]any{}
	for rows.Next() {
		var id string
		var n, e, rejected, prompt, o, read, write, hits, bound int64
		var c *string
		if err := rows.Scan(&id, &n, &e, &rejected, &prompt, &o, &read, &write, &hits, &bound, &c); err != nil {
			return nil, err
		}
		out = append(out, map[string]any{"client": id, "name": clientdetect.Name(id), "requests": n, "errors": e, "rejected": rejected,
			"inputTokens": prompt, "outputTokens": o, "cacheReadTokens": read, "cacheWriteTokens": write,
			"cacheHitRate": cacheHitRate(read, prompt), "affinityHits": hits, "affinityBound": bound,
			"affinityHitRate": ratio(hits, bound), "charge": numericString(c)})
	}
	return out, rows.Err()
}

// cacheHitRate is the prompt cache hit ratio: cache-read tokens / prompt
// tokens, where prompt = input + cache read + cache write (protocol.Usage
// counts input without cache tokens). nil without prompt tokens.
func cacheHitRate(read, prompt int64) *float64 {
	if prompt <= 0 {
		return nil
	}
	r := float64(read) / float64(prompt)
	return &r
}

func (h *Handler) summary(w http.ResponseWriter, r *http.Request) {
	f, err := h.parseFilter(r, 92)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	ctx := r.Context()
	out, err := h.buildSummary(ctx, f)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

func (h *Handler) buildSummary(ctx context.Context, f *filter) (map[string]any, error) {
	where := f.sql()
	dl := h.pool.Dialect()
	var reqs, ok, errs, rejected, in, outTok, cacheRead, cacheWrite int64
	var cost, charge *string
	var p50, p95, p99, ttft, ttft95, tps95 *float64
	err := h.pool.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE status_code < 400), count(*) FILTER (WHERE status_code BETWEEN 500 AND 599), count(*) FILTER (WHERE status_code BETWEEN 400 AND 499),
		coalesce(sum(input_tokens + cache_read_tokens + cache_write_tokens), 0), coalesce(sum(output_tokens), 0),
		coalesce(sum(cache_read_tokens), 0), coalesce(sum(cache_write_tokens), 0),
		`+dl.SumText("cost_nano")+`, `+dl.SumText("charge_nano")+`,
		`+dl.Percentile(0.5, "duration_ms")+`, `+dl.Percentile(0.95, "duration_ms")+`,
		`+dl.Percentile(0.99, "duration_ms")+`, `+dl.Percentile(0.5, "ttft_ms")+`, `+dl.Percentile(.95, ttftExpr)+`, `+dl.Percentile(.95, tpsExpr)+`
		FROM request_logs l`+where, f.args...).Scan(&reqs, &ok, &errs, &rejected, &in, &outTok, &cacheRead, &cacheWrite, &cost, &charge, &p50, &p95, &p99, &ttft, &ttft95, &tps95)
	if err != nil {
		return nil, err
	}
	rate := 0.0
	if reqs > 0 {
		rate = float64(ok) / float64(reqs)
	}
	round := func(v *float64) *int64 {
		if v == nil {
			return nil
		}
		n := int64(*v + 0.5)
		return &n
	}
	totals := map[string]any{
		"requests": reqs, "success": ok, "errors": errs, "rejected": rejected, "successRate": rate, "failureRate": ratio(errs, reqs), "inputTokens": in, "outputTokens": outTok,
		"cost": nil, "charge": numericString(charge),
		"latencyP50Ms": round(p50), "latencyP95Ms": round(p95), "latencyP99Ms": round(p99), "ttftP50Ms": round(ttft), "ttftP95Ms": ttft95, "tpsP95": tps95,
		// Prompt cache hits (phase12-api.md §5): inputTokens is the prompt.
		"cacheReadTokens": cacheRead, "cacheWriteTokens": cacheWrite, "cacheHitRate": cacheHitRate(cacheRead, in),
	}
	if f.seeAll {
		totals["cost"] = numericString(cost)
	}

	daily := []map[string]any{}
	rows, err := h.pool.Query(ctx, `SELECT `+dl.DateUTC("started_at")+` d, count(*),
		count(*) FILTER (WHERE status_code BETWEEN 500 AND 599), count(*) FILTER (WHERE status_code BETWEEN 400 AND 499), coalesce(sum(input_tokens + cache_read_tokens + cache_write_tokens), 0),
		coalesce(sum(output_tokens), 0), `+dl.SumText("charge_nano")+`
		FROM request_logs l`+where+` GROUP BY d ORDER BY d`, f.args...)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var d string
		var n, e, rejected, i, o int64
		var c *string
		if err := rows.Scan(&d, &n, &e, &rejected, &i, &o, &c); err != nil {
			rows.Close()
			return nil, err
		}
		daily = append(daily, map[string]any{"date": d, "requests": n, "errors": e, "rejected": rejected, "inputTokens": i, "outputTokens": o, "charge": numericString(c)})
	}
	rows.Close()

	byModel := []map[string]any{}
	rows, err = h.pool.Query(ctx, `SELECT model, count(*), count(*) FILTER (WHERE status_code BETWEEN 500 AND 599), count(*) FILTER (WHERE status_code BETWEEN 400 AND 499),
		coalesce(sum(input_tokens + cache_read_tokens + cache_write_tokens), 0), coalesce(sum(output_tokens), 0), `+dl.SumText("charge_nano")+`
		FROM request_logs l`+where+` GROUP BY model ORDER BY count(*) DESC, model LIMIT 50`, f.args...)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var m string
		var n, e, rejected, i, o int64
		var c *string
		if err := rows.Scan(&m, &n, &e, &rejected, &i, &o, &c); err != nil {
			rows.Close()
			return nil, err
		}
		byModel = append(byModel, map[string]any{"model": m, "requests": n, "errors": e, "rejected": rejected, "inputTokens": i, "outputTokens": o, "charge": numericString(c)})
	}
	rows.Close()

	byChannel := []map[string]any{}
	rows, err = h.pool.Query(ctx, `SELECT channel_id, max(channel_name), count(*), count(*) FILTER (WHERE status_code BETWEEN 500 AND 599), count(*) FILTER (WHERE status_code BETWEEN 400 AND 499),
		`+dl.Percentile(0.95, "duration_ms")+`, `+dl.Percentile(.95, ttftExpr)+`, `+dl.Percentile(.95, tpsExpr)+`, coalesce(sum(input_tokens + cache_read_tokens + cache_write_tokens), 0),
		coalesce(sum(cache_read_tokens), 0)
		FROM request_logs l`+where+` GROUP BY channel_id ORDER BY count(*) DESC, max(channel_name), channel_id LIMIT 50`, f.args...)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var id *uuid.UUID
		var name *string
		var n, e, rejected, prompt, read int64
		var p *float64
		if err := rows.Scan(&id, &name, &n, &e, &rejected, &p, &ttft95, &tps95, &prompt, &read); err != nil {
			rows.Close()
			return nil, err
		}
		byChannel = append(byChannel, map[string]any{"channelId": id, "channelName": name, "requests": n, "errors": e, "rejected": rejected, "latencyP95Ms": round(p), "ttftP95Ms": ttft95, "tpsP95": tps95,
			"inputTokens": prompt, "cacheReadTokens": read, "cacheHitRate": cacheHitRate(read, prompt)})
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	// Session affinity outcomes (phase12-api.md §4); empty without rules.
	aff := map[string]int64{}
	rows, err = h.pool.Query(ctx, `SELECT affinity, count(*) FROM request_logs l`+where+` AND l.affinity IS NOT NULL GROUP BY affinity`, f.args...)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var o string
		var n int64
		if err := rows.Scan(&o, &n); err != nil {
			rows.Close()
			return nil, err
		}
		aff[o] = n
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	clients, err := h.byClient(ctx, where, f.args)
	if err != nil {
		return nil, err
	}
	nodes, err := h.nodeStats(ctx, f)
	if err != nil {
		return nil, err
	}
	return map[string]any{"byNode": nodes, "from": f.from, "to": f.to, "totals": totals, "daily": daily, "byModel": byModel, "byChannel": byChannel,
		"affinity": aff, "byClient": clients}, nil
}
