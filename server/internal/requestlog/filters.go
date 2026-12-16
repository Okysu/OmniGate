package requestlog

import (
	"context"
	"net/http"
	"strconv"
	"strings"

	"github.com/google/uuid"
	"omnigate/internal/apperr"
	"omnigate/internal/platform/db"
	"omnigate/internal/platform/httpx"
)

const tpsExpr = `CASE WHEN NOT usage_estimated AND output_tokens>0 AND
 ((stream AND ttft_ms>=0 AND duration_ms>ttft_ms) OR (NOT stream AND duration_ms>0))
 THEN 1000.0 * output_tokens / NULLIF(duration_ms - CASE WHEN stream THEN ttft_ms ELSE 0 END,0) END`
const ttftExpr = "CASE WHEN ttft_ms>=0 THEN ttft_ms END"

func (f *filter) extra(r *http.Request, d db.Dialect) error {
	q := r.URL.Query()
	if v := q.Get("channelId"); v != "" {
		ids := strings.Split(v, ",")
		if len(ids) > 200 {
			return apperr.Validation("最多选择 200 个渠道", nil)
		}
		vars := make([]string, 0, len(ids))
		for _, s := range ids {
			id, err := uuid.Parse(s)
			if err != nil {
				return apperr.Validation("channelId 不是合法的 UUID", nil)
			}
			f.args = append(f.args, id)
			vars = append(vars, "$"+strconv.Itoa(len(f.args)))
		}
		f.where = append(f.where, "l.channel_id IN ("+strings.Join(vars, ",")+")")
	}
	for _, key := range []string{"entryNode", "executionNode", "requestedEffort", "upstreamEffort"} {
		if v := q.Get(key); v != "" {
			f.add(lastAttempt(d, key)+" = ?", v)
		}
	}
	for key, col := range map[string]string{"inbound": "inbound", "tier": "channel_tier", "errorClass": "error_class", "requestId": "request_id", "servedModel": "COALESCE(l.served_model,l.model)", "upstreamModel": "upstream_model", "path": "request_path", "keyName": "key_name"} {
		if v := q.Get(key); v != "" {
			f.add(col+" = ?", v)
		}
	}
	for key, col := range map[string]string{"minTtft": "ttft_ms", "minDuration": "duration_ms", "minInput": "(input_tokens+cache_read_tokens+cache_write_tokens)", "minOutput": "output_tokens", "statusCode": "status_code"} {
		if v := q.Get(key); v != "" {
			n, err := strconv.ParseInt(v, 10, 32)
			if err != nil || n < 0 {
				return apperr.Validation(key+" 必须是非负整数", nil)
			}
			if key == "statusCode" {
				f.add(col+" = ?", n)
			} else {
				f.add(col+" >= ?", n)
			}
		}
	}
	for key, opts := range map[string]map[string]string{
		"stream":   {"yes": "l.stream", "no": "NOT l.stream"},
		"billing":  {"wallet": "charge_nano>0", "plan": "subscription_id IS NOT NULL", "free": "charge_nano=0 AND subscription_id IS NULL"},
		"cache":    {"hit": "cache_read_tokens>0", "miss": "cache_read_tokens=0"},
		"retry":    {"yes": "attempts>1", "no": "attempts=1"},
		"fallback": {"yes": "served_model IS NOT NULL AND served_model<>model", "no": "COALESCE(served_model,model)=model"},
		"compat":   {"yes": "COALESCE(compat_warnings,'')<>''", "no": "COALESCE(compat_warnings,'')=''"},
	} {
		if v := q.Get(key); v != "" {
			cond, ok := opts[v]
			if !ok {
				return apperr.Validation(key+" 无效", nil)
			}
			f.where = append(f.where, cond)
		}
	}
	return nil
}

// Only reveal channel names already visible in this user's log range.
func (h *Handler) logChannels(w http.ResponseWriter, r *http.Request) {
	f, err := h.parseFilter(r, 92)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	rows, err := h.pool.Query(r.Context(), `SELECT l.channel_id, COALESCE(MAX(l.channel_name),'') FROM request_logs l`+f.sql()+` AND l.channel_id IS NOT NULL GROUP BY l.channel_id ORDER BY MAX(l.channel_name),l.channel_id`, f.args...)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	defer rows.Close()
	items := []map[string]string{}
	for rows.Next() {
		var id uuid.UUID
		var name string
		if err = rows.Scan(&id, &name); err != nil {
			httpx.WriteError(w, r, err)
			return
		}
		items = append(items, map[string]string{"value": id.String(), "label": name})
	}
	if err = rows.Err(); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, 200, map[string]any{"items": items})
}

// Only called with hardcoded field names.
func lastAttempt(d db.Dialect, key string) string {
	if d == db.SQLite {
		return "json_extract(l.fallback_path, '$[#-1]." + key + "')"
	}
	return "l.fallback_path -> -1 ->> '" + key + "'"
}
func (h *Handler) nodeStats(ctx context.Context, f *filter) ([]map[string]any, error) {
	dl := h.pool.Dialect()
	rows, err := h.pool.Query(ctx, "SELECT "+lastAttempt(dl, "entryNode")+", "+lastAttempt(dl, "executionNode")+", count(*),count(*) FILTER (WHERE status_code BETWEEN 500 AND 599),count(*) FILTER (WHERE status_code BETWEEN 400 AND 499),"+dl.Percentile(.95, ttftExpr)+","+dl.Percentile(.95, tpsExpr)+" FROM request_logs l"+f.sql()+" AND "+lastAttempt(dl, "entryNode")+" IS NOT NULL GROUP BY 1,2 ORDER BY count(*) DESC,1,2", f.args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	items := []map[string]any{}
	for rows.Next() {
		var entry string
		var execution *string
		var requests, failed, rejected int64
		var ttft, tps *float64
		if err = rows.Scan(&entry, &execution, &requests, &failed, &rejected, &ttft, &tps); err != nil {
			return nil, err
		}
		items = append(items, map[string]any{"entryNode": entry, "executionNode": execution, "requests": requests, "errors": failed, "rejected": rejected, "ttftP95Ms": ttft, "tpsP95": tps})
	}
	return items, rows.Err()
}
