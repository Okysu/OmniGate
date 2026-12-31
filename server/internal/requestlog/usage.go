package requestlog

import (
	"context"
	"net/http"
	"strconv"
	"time"

	"github.com/google/uuid"
	"omnigate/internal/apperr"
	"omnigate/internal/auth"
	"omnigate/internal/authz"
	"omnigate/internal/platform/httpx"
)

// usageRow is accumulated usage; inputTokens excludes cache tokens, and
// totalTokens = input + cache read + cache write + output.
type usageRow struct {
	Requests         int64    `json:"requests"`
	Errors           int64    `json:"errors"`
	Rejected         int64    `json:"rejected"`
	InputTokens      int64    `json:"inputTokens"`
	OutputTokens     int64    `json:"outputTokens"`
	CacheReadTokens  int64    `json:"cacheReadTokens"`
	CacheWriteTokens int64    `json:"cacheWriteTokens"`
	ReasoningTokens  int64    `json:"reasoningTokens"`
	Images           int64    `json:"images"`
	TotalTokens      int64    `json:"totalTokens"`
	CacheHitRate     *float64 `json:"cacheHitRate"`
	Charge           string   `json:"charge"`
	QuotaCharge      string   `json:"quotaCharge"`
	Cost             *string  `json:"cost"`
}
type usageGroup struct {
	key string
	usageRow
}

// usageScope selects usage across the archive and the retained logs. Days are
// UTC dates (YYYY-MM-DD), both inclusive and optional.
type usageScope struct {
	from, to  string
	user, key *uuid.UUID
}

// source is a FROM item with one row per archived day or retained request.
func (h *Handler) usageSource(s usageScope) (string, []any) {
	var args []any
	arg := func(v any) string {
		args = append(args, v)
		return "$" + strconv.Itoa(len(args))
	}
	logs, days := logUsageRows(h.pool.Dialect(), "request_logs"), ""
	if s.user != nil {
		p := arg(*s.user)
		logs, days = logs+" AND l.user_id = "+p, days+" AND user_id = "+p
	}
	if s.key != nil {
		p := arg(*s.key)
		logs, days = logs+" AND l.key_id = "+p, days+" AND key_id = "+p
	}
	if s.from != "" {
		t, _ := time.Parse(time.DateOnly, s.from)
		logs, days = logs+" AND l.started_at >= "+arg(t), days+" AND day >= "+arg(s.from)
	}
	if s.to != "" {
		t, _ := time.Parse(time.DateOnly, s.to)
		logs, days = logs+" AND l.started_at < "+arg(t.AddDate(0, 0, 1)), days+" AND day <= "+arg(s.to)
	}
	cols := usageKeys
	for _, c := range usageSums {
		cols += ", " + c.col
	}
	return "(SELECT " + cols + " FROM usage_daily WHERE true" + days + " UNION ALL SELECT " + cols + " FROM (" + logs + ") r) u", args
}

// usageBy sums the usage per value of expr ("" = one total row).
func (h *Handler) usageBy(ctx context.Context, s usageScope, expr, order string, cost bool) ([]usageGroup, error) {
	src, args := h.usageSource(s)
	dl := h.pool.Dialect()
	sum := func(col string) string { return "CAST(COALESCE(sum(" + col + "), 0) AS bigint)" }
	group := " GROUP BY 1"
	if expr == "" {
		expr, group = "''", ""
	}
	rows, err := h.pool.Query(ctx, "SELECT "+expr+" AS k, "+sum("requests")+" AS requests, "+sum("errors")+", "+sum("rejected")+", "+sum("input_tokens")+", "+
		sum("output_tokens")+", "+sum("cache_read_tokens")+", "+sum("cache_write_tokens")+", "+sum("reasoning_tokens")+", "+sum("images")+", "+
		sum("input_tokens + cache_read_tokens + cache_write_tokens + output_tokens")+" AS total, "+
		dl.SumText("charge_nano")+", "+dl.SumText("quota_charge_nano")+", "+dl.SumText("cost_nano")+" FROM "+src+group+order, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []usageGroup{}
	for rows.Next() {
		var g usageGroup
		var charge, quota, spent *string
		if err := rows.Scan(&g.key, &g.Requests, &g.Errors, &g.Rejected, &g.InputTokens, &g.OutputTokens, &g.CacheReadTokens, &g.CacheWriteTokens,
			&g.ReasoningTokens, &g.Images, &g.TotalTokens, &charge, &quota, &spent); err != nil {
			return nil, err
		}
		g.Charge, g.QuotaCharge = numericString(charge), numericString(quota)
		g.CacheHitRate = cacheHitRate(g.CacheReadTokens, g.InputTokens+g.CacheReadTokens+g.CacheWriteTokens)
		if cost {
			c := numericString(spent)
			g.Cost = &c
		}
		out = append(out, g)
	}
	return out, rows.Err()
}

const mostTokens = " ORDER BY total DESC, requests DESC, k LIMIT 100"

// usage is the accumulated usage of model requests over any period, including
// days whose detailed logs are gone (GET /api/stats/usage).
func (h *Handler) usage(w http.ResponseWriter, r *http.Request) {
	out, err := h.buildUsage(r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

func (h *Handler) buildUsage(r *http.Request) (map[string]any, error) {
	ctx, q, p := r.Context(), r.URL.Query(), auth.PrincipalFrom(r.Context())
	all := p.Can(authz.StatsAll)
	s := usageScope{from: q.Get("from"), to: q.Get("to")}
	for name, v := range map[string]string{"from": s.from, "to": s.to} {
		if v == "" {
			continue
		}
		if _, err := time.Parse(time.DateOnly, v); err != nil {
			return nil, apperr.Validation(name+" 必须是 YYYY-MM-DD 日期（UTC）", nil)
		}
	}
	if s.from != "" && s.to != "" && s.from > s.to {
		return nil, apperr.Validation("开始日期不能晚于结束日期", nil)
	}
	for name, dst := range map[string]**uuid.UUID{"userId": &s.user, "keyId": &s.key} {
		if v := q.Get(name); v != "" {
			id, err := uuid.Parse(v)
			if err != nil {
				return nil, apperr.Validation(name+" 不是合法的 UUID", nil)
			}
			*dst = &id
		}
	}
	if !all {
		s.user = &p.UserID
	}

	days, err := h.usageBy(ctx, s, "day", " ORDER BY k", all)
	if err != nil {
		return nil, err
	}
	total, err := h.usageBy(ctx, s, "", "", all)
	if err != nil {
		return nil, err
	}
	models, err := h.usageBy(ctx, s, "model", mostTokens, all)
	if err != nil {
		return nil, err
	}
	keys, err := h.usageBy(ctx, s, "CAST(key_id AS text)", mostTokens, all)
	if err != nil {
		return nil, err
	}
	names := map[string]string{}
	for _, k := range keys {
		id, err := uuid.Parse(k.key)
		if err != nil || id == uuid.Nil {
			continue
		}
		var name string
		// Deleted keys keep their usage but may have lost their name.
		if h.pool.QueryRow(ctx, "SELECT name FROM gateway_keys WHERE id = $1", id).Scan(&name) == nil {
			names[k.key] = name
		}
	}
	type day struct {
		Date string `json:"date"`
		usageRow
	}
	type model struct {
		Model string `json:"model"`
		usageRow
	}
	type key struct {
		KeyID   *string `json:"keyId"`
		KeyName *string `json:"keyName"`
		usageRow
	}
	daily, byModel, byKey := []day{}, []model{}, []key{}
	for _, g := range days {
		daily = append(daily, day{g.key, g.usageRow})
	}
	for _, g := range models {
		byModel = append(byModel, model{g.key, g.usageRow})
	}
	for _, g := range keys {
		k := key{usageRow: g.usageRow}
		if g.key != uuid.Nil.String() {
			k.KeyID = &g.key
		}
		if name, ok := names[g.key]; ok {
			k.KeyName = &name
		}
		byKey = append(byKey, k)
	}
	return map[string]any{"from": s.from, "to": s.to, "totals": total[0].usageRow, "daily": daily, "byModel": byModel, "byKey": byKey}, nil
}
