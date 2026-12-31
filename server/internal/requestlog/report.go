package requestlog

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"time"

	"github.com/google/uuid"
	"omnigate/internal/apperr"
	"omnigate/internal/auth"
	"omnigate/internal/clientdetect"
	"omnigate/internal/platform/db"
	"omnigate/internal/platform/httpx"
)

// reportZone is the calendar of the annual report and of lottery_days.
var reportZone = time.FixedZone("UTC+8", 8*3600)

type reportDay struct {
	Date     string `json:"date"`
	Requests int64  `json:"requests"`
	Tokens   int64  `json:"tokens"`
	// Paid days are known even where no hourly usage was kept.
	Active bool `json:"active"`
}
type reportShare struct {
	Name     string `json:"name"`
	Requests int64  `json:"requests"`
	Tokens   int64  `json:"tokens"`
}

// Report is one person's year. Requests are successful model requests.
type Report struct {
	Year       int       `json:"year"`
	JoinedAt   time.Time `json:"joinedAt"`
	Requests   int64     `json:"requests"`
	Tokens     int64     `json:"tokens"`
	Output     int64     `json:"outputTokens"`
	CacheRead  int64     `json:"cacheReadTokens"`
	Images     int64     `json:"images"`
	Spent      string    `json:"spent"`
	ActiveDays int       `json:"activeDays"`
	Streak     int       `json:"streak"`
	// Beats is the share (0-1) of the year's paying users who spent less;
	// null when there are too few to compare.
	Beats *float64    `json:"beats"`
	Days  []reportDay `json:"days"`
	Hours [24]int64   `json:"hours"`
	// NightDays counts days with requests between 00:00 and 05:00. LatestNight
	// is the start of the latest such hour.
	NightDays   int           `json:"nightDays"`
	LatestNight *time.Time    `json:"latestNight"`
	Models      []reportShare `json:"models"`
	ModelCount  int           `json:"modelCount"`
	Clients     []reportShare `json:"clients"`
	// DetailSince is the first day with detailed usage if the person was
	// already active before it; earlier logs were removed without a summary.
	DetailSince *string `json:"detailSince"`
}

func (h *Handler) annualReport(w http.ResponseWriter, r *http.Request) {
	now := time.Now().In(reportZone)
	year := now.Year()
	if v := r.URL.Query().Get("year"); v != "" {
		n, err := strconv.Atoi(v)
		if err != nil || n < 2020 || n > now.Year() {
			httpx.WriteError(w, r, apperr.Validation("年份无效", nil))
			return
		}
		year = n
	}
	out, err := h.Report(r.Context(), auth.PrincipalFrom(r.Context()).UserID, year)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "private, no-store")
	httpx.WriteJSON(w, http.StatusOK, out)
}

// Report summarises user's year (UTC+8).
func (h *Handler) Report(ctx context.Context, user uuid.UUID, year int) (*Report, error) {
	start := time.Date(year, 1, 1, 0, 0, 0, 0, reportZone)
	end := start.AddDate(1, 0, 0)
	first, last := start.Format(time.DateOnly), end.AddDate(0, 0, -1).Format(time.DateOnly)
	out := &Report{Year: year, Days: []reportDay{}, Models: []reportShare{}, Clients: []reportShare{}}
	if err := h.pool.QueryRow(ctx, "SELECT created_at FROM users WHERE id = $1", user).Scan(&out.JoinedAt); err != nil {
		return nil, err
	}

	days := map[string]*reportDay{}
	rows, err := h.pool.Query(ctx, `SELECT day, hour, CAST(sum(requests) AS bigint), CAST(sum(tokens) AS bigint) FROM (
		SELECT day, hour, requests, tokens FROM usage_hours WHERE user_id = $1 AND day >= $2 AND day <= $3
		UNION ALL SELECT day, hour, requests, tokens FROM (`+activeHours(h.pool.Dialect(), "request_logs")+` AND l.user_id = $1 AND l.started_at >= $4 AND l.started_at < $5) r
		) u GROUP BY day, hour`, user, start.UTC().Format(time.DateOnly), last, start.UTC(), end.UTC())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	nights := map[string]bool{}
	for rows.Next() {
		var day string
		var hour, requests, tokens int64
		if err := rows.Scan(&day, &hour, &requests, &tokens); err != nil {
			return nil, err
		}
		at, err := time.Parse(time.DateOnly, day)
		if err != nil {
			return nil, err
		}
		at = at.Add(time.Duration(hour) * time.Hour).In(reportZone)
		if at.Before(start) || !at.Before(end) {
			continue
		}
		date := at.Format(time.DateOnly)
		d := days[date]
		if d == nil {
			d = &reportDay{Date: date, Active: true}
			days[date] = d
		}
		d.Requests += requests
		d.Tokens += tokens
		out.Requests += requests
		out.Tokens += tokens
		out.Hours[at.Hour()] += requests
		if at.Hour() < 5 {
			nights[date] = true
			if out.LatestNight == nil || at.Hour() > out.LatestNight.Hour() || at.Hour() == out.LatestNight.Hour() && at.After(*out.LatestNight) {
				out.LatestNight = &at
			}
		}
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	rows.Close()
	out.NightDays = len(nights)

	detail := ""
	for date := range days {
		if detail == "" || date < detail {
			detail = date
		}
	}
	paid, err := h.pool.Query(ctx, "SELECT day, spent_nano FROM lottery_days WHERE user_id = $1 AND day >= $2 AND day <= $3", user, first, last)
	if err != nil {
		return nil, err
	}
	defer paid.Close()
	var spent int64
	for paid.Next() {
		var date string
		var n int64
		if err := paid.Scan(&date, &n); err != nil {
			return nil, err
		}
		spent += n
		if days[date] == nil {
			days[date] = &reportDay{Date: date, Active: true}
			if detail == "" || date < detail {
				out.DetailSince = &detail
			}
		}
	}
	if err := paid.Err(); err != nil {
		return nil, err
	}
	paid.Close()
	nano := strconv.FormatInt(spent, 10)
	out.Spent = numericString(&nano)

	streak := 0
	for d := start; d.Before(end); d = d.AddDate(0, 0, 1) {
		day := days[d.Format(time.DateOnly)]
		if day == nil {
			streak = 0
			continue
		}
		streak++
		out.ActiveDays++
		out.Streak = max(out.Streak, streak)
		out.Days = append(out.Days, *day)
	}

	scope := usageScope{from: first, to: last, user: &user}
	total, err := h.usageBy(ctx, scope, "", "", false)
	if err != nil {
		return nil, err
	}
	out.Output, out.CacheRead, out.Images = total[0].OutputTokens, total[0].CacheReadTokens, total[0].Images
	share := func(expr string) ([]reportShare, error) {
		groups, err := h.usageBy(ctx, scope, expr, " ORDER BY requests DESC, total DESC, k", false)
		list := []reportShare{}
		for _, g := range groups {
			if n := g.Requests - g.Errors - g.Rejected; n > 0 {
				list = append(list, reportShare{Name: g.key, Requests: n, Tokens: g.TotalTokens})
			}
		}
		return list, err
	}
	if out.Models, err = share("model"); err != nil {
		return nil, err
	}
	out.ModelCount = len(out.Models)
	out.Models = out.Models[:min(5, len(out.Models))]
	if out.Clients, err = share("client"); err != nil {
		return nil, err
	}
	kept := out.Clients[:0]
	for _, c := range out.Clients {
		if c.Name != clientdetect.Unknown && len(kept) < 3 {
			c.Name = clientdetect.Name(c.Name)
			kept = append(kept, c)
		}
	}
	out.Clients = kept

	if spent > 0 {
		var all, below int64
		if err := h.pool.QueryRow(ctx, `SELECT count(*), count(*) FILTER (WHERE total < $3) FROM (
			SELECT sum(spent_nano) AS total FROM lottery_days WHERE day >= $1 AND day <= $2 GROUP BY user_id) t`, first, last, spent).Scan(&all, &below); err != nil && !db.IsNoRows(err) {
			return nil, err
		}
		if all >= 10 {
			out.Beats = ratio(below, all-1)
		}
	}
	return out, nil
}

// ReportFacts describes the year to a language model: totals and model names,
// without anything that identifies the person. Empty without usage.
func (h *Handler) ReportFacts(ctx context.Context, user uuid.UUID, year int) (string, error) {
	r, err := h.Report(ctx, user, year)
	if err != nil || r.Requests == 0 {
		return "", err
	}
	facts := map[string]any{"年份": r.Year, "使用天数": r.ActiveDays, "最长连续天数": r.Streak, "成功请求数": r.Requests, "Token 总量": chineseCount(r.Tokens),
		"用过的模型数": r.ModelCount}
	if len(r.Models) > 0 {
		facts["最常用的模型"], facts["最常用模型的请求数"] = r.Models[0].Name, r.Models[0].Requests
	}
	if len(r.Clients) > 0 {
		facts["最常用的客户端"] = r.Clients[0].Name
	}
	busiest, hour := reportDay{}, 0
	for _, d := range r.Days {
		if d.Requests > busiest.Requests {
			busiest = d
		}
	}
	for i, n := range r.Hours {
		if n > r.Hours[hour] {
			hour = i
		}
	}
	day, _ := time.Parse(time.DateOnly, busiest.Date)
	facts["最忙的一天"], facts["最忙一天的请求数"] = day.Format("1月2日"), busiest.Requests
	facts["最活跃的时段"] = strconv.Itoa(hour) + " 点"
	if r.NightDays > 0 {
		facts["凌晨 0 到 5 点仍在使用的天数"] = r.NightDays
		facts["最晚的一次"] = r.LatestNight.Format("1月2日") + "凌晨 " + strconv.Itoa(r.LatestNight.Hour()) + " 点"
	}
	if r.Images > 0 {
		facts["生成图片数"] = r.Images
	}
	if r.CacheRead > 0 {
		facts["缓存命中的 Token"] = chineseCount(r.CacheRead)
	}
	raw, err := json.Marshal(facts)
	return string(raw), err
}

func chineseCount(n int64) string {
	switch {
	case n >= 1e8:
		return strconv.FormatFloat(float64(n)/1e8, 'f', 1, 64) + " 亿"
	case n >= 1e4:
		return strconv.FormatFloat(float64(n)/1e4, 'f', 1, 64) + " 万"
	}
	return strconv.FormatInt(n, 10)
}
