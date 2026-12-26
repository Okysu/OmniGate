package subscription

import (
	"context"
	"fmt"
	"math/big"
	"time"

	"github.com/google/uuid"

	"omnigate/internal/platform/db"
	"omnigate/internal/protocol"
)

// UsageForecast is advisory and only included on the owner's opt-in console
// read. An empty Rate means we don't have enough observations to extrapolate.
type UsageForecast struct {
	AsOf            time.Time  `json:"asOf"`
	Through         time.Time  `json:"through"`
	ExhaustsAt      *time.Time `json:"exhaustsAt,omitempty"`
	Days            int        `json:"days"`             // complete days sampled; zero for short windows
	Rate            string     `json:"rate,omitempty"`   // weighted units per day or per hour
	Budget          string     `json:"budget,omitempty"` // even pace until Through
	Left            string     `json:"left,omitempty"`   // projected balance, zero on interruption
	RemainingTokens int64      `json:"remainingTokens,omitempty"`
}

const historyHours = 7 * 24

type usageHistory struct {
	rule   *compiledRule
	view   *RuleUsage
	end    time.Time
	recent tokenSample
	hours  [historyHours]struct {
		units Dec
		count int
	}
}

// subscription_charges is the deduplicated settlement ledger. Amounts already
// include cache pricing, but precede the individual rule's model weight. Fetch
// one aggregate per active subscription, model and trailing hour, never prompts.
func (s *Service) addForecasts(ctx context.Context, owner uuid.UUID, items []*SubscriptionView) error {
	now := dbTime(s.now())
	bySub := make(map[uuid.UUID][]*usageHistory)
	for _, sub := range items {
		if sub.User.ID != owner || sub.Status != StatusActive || sub.StartsAt.After(now) || !sub.EndsAt.After(now) {
			continue
		}
		for i := range sub.Rules {
			v := &sub.Rules[i]
			// A rolling reset releases just one bucket, not the whole limit.
			if v.Exceeded || v.WindowStart == nil || v.Window.Kind == WindowRolling ||
				(v.Meter != MeterCharge && v.Meter != MeterRequests && v.Meter != MeterTokensInput &&
					v.Meter != MeterTokensOutput && v.Meter != MeterTokensTotal) {
				continue
			}
			end := sub.EndsAt
			if v.ResetsAt != nil && v.ResetsAt.Before(end) {
				end = *v.ResetsAt
			}
			if !end.After(now) {
				continue
			}
			r, err := compileRule(v.Rule, nil, "")
			if err != nil {
				return err
			}
			bySub[sub.ID] = append(bySub[sub.ID], &usageHistory{rule: r, view: v, end: end})
		}
	}
	if len(bySub) == 0 {
		return nil
	}
	// Keep this optional read bounded even for very high volume accounts.
	ctx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	hour := "floor(extract(epoch from ($2::timestamptz - c.created_at)) / 3600)::int"
	if s.pool.Dialect() == db.SQLite {
		hour = "(unixepoch($2) - unixepoch(c.created_at)) / 3600"
	}
	rows, err := s.pool.Query(ctx, `SELECT c.subscription_id, c.model, `+hour+`,
		count(*), `+s.pool.Dialect().SumText("c.quota_charge_nano")+`
		FROM subscriptions s JOIN subscription_charges c ON c.subscription_id = s.id
		WHERE s.user_id = $1 AND s.status = 'active' AND s.starts_at <= $2 AND s.ends_at > $2
		  AND c.created_at >= s.starts_at AND c.created_at > $3 AND c.created_at <= $2
		GROUP BY 1, 2, 3`, owner, now, now.Add(-historyHours*time.Hour))
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id uuid.UUID
		var model, total string
		var age, count int
		if err := rows.Scan(&id, &model, &age, &count, &total); err != nil {
			return err
		}
		nano, ok := new(big.Int).SetString(total, 10)
		if !ok {
			return fmt.Errorf("subscription: invalid charge sum")
		}
		if age < 0 || age >= historyHours {
			continue
		}
		for _, h := range bySub[id] {
			if (h.rule.Meter != MeterCharge && h.rule.Meter != MeterRequests) || !h.rule.appliesTo(model) {
				continue
			}
			units := Dec{nano}
			if h.rule.Meter == MeterRequests {
				units = DecInt(int64(count))
			}
			units = h.rule.weighted(model, units)
			if units.Sign() > 0 {
				b := &h.hours[age]
				b.units = b.units.Add(units)
				b.count += count
			}
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	rows.Close()
	// A failed optional token query must not discard ledger-based forecasts
	// or turn partial query results into a usage estimate.
	tokenErr := s.tokenHistory(ctx, owner, now, bySub)
	for _, sub := range items {
		for _, h := range bySub[sub.ID] {
			if tokenErr != nil && h.rule.Meter != MeterCharge && h.rule.Meter != MeterRequests {
				continue
			}
			h.view.Forecast = h.predict(sub.StartsAt, now)
			if tokenErr == nil && h.view.Forecast != nil && (h.rule.Meter == MeterCharge || h.rule.Meter == MeterRequests) {
				h.view.Forecast.RemainingTokens = h.recent.estimate(MustDec(h.view.Remaining))
			}
		}
	}
	return tokenErr
}

// Aggregate before reading into Go. Both sides of the token conversion
// come from the same rows even when the request log has been pruned.
func (s *Service) tokenHistory(ctx context.Context, owner uuid.UUID, now time.Time, bySub map[uuid.UUID][]*usageHistory) error {
	hour := "floor(extract(epoch from ($2::timestamptz - l.started_at)) / 3600)::int"
	if s.pool.Dialect() == db.SQLite {
		hour = "(unixepoch($2) - unixepoch(l.started_at)) / 3600"
	}
	rows, err := s.pool.Query(ctx, `SELECT l.subscription_id,COALESCE(NULLIF(l.served_model,''),l.model),`+hour+`,
		count(*),sum(l.input_tokens),sum(l.cache_read_tokens),sum(l.cache_write_tokens),sum(l.output_tokens),
		`+s.pool.Dialect().SumText("l.quota_charge_nano")+`,
		max(CASE WHEN l.image_count>0 OR l.image_input_tokens>0 OR l.audio_seconds>0 OR l.audio_input_tokens>0
			OR l.audio_output_tokens>0 OR l.input_characters>0
			OR (l.input_tokens=0 AND l.output_tokens=0 AND l.cache_read_tokens=0 AND l.cache_write_tokens=0)
			THEN 1 ELSE 0 END)
		FROM request_logs l JOIN subscriptions s ON s.id=l.subscription_id
		WHERE l.user_id=$1 AND s.user_id=$1 AND s.status='active' AND s.starts_at <= $2 AND s.ends_at > $2
		  AND l.started_at >= s.starts_at AND l.started_at > $3 AND l.started_at <= $2
		  AND l.status_code >= 200 AND l.status_code < 300 AND l.channel_tier='platform'
		GROUP BY 1,2,3`, owner, now, now.Add(-historyHours*time.Hour))
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var id uuid.UUID
		var model, total string
		var u protocol.Usage
		var age, count, mixed int
		if err := rows.Scan(&id, &model, &age, &count, &u.Input, &u.CacheRead, &u.CacheWrite, &u.Output, &total, &mixed); err != nil {
			return err
		}
		if age < 0 || age >= historyHours {
			continue
		}
		nano, ok := new(big.Int).SetString(total, 10)
		if !ok {
			return fmt.Errorf("subscription: invalid request sum")
		}
		for _, h := range bySub[id] {
			r := h.rule
			if !r.appliesTo(model) {
				continue
			}
			switch r.Meter {
			case MeterCharge, MeterRequests:
				units := Dec{nano}
				if r.Meter == MeterRequests {
					units = DecInt(int64(count))
				}
				h.recent.add(r.weighted(model, units), u.Input+u.CacheRead+u.CacheWrite+u.Output, count, mixed == 0)
			default:
				if units := r.units(model, u, 0); units.Sign() > 0 {
					b := &h.hours[age]
					b.units = b.units.Add(units)
					b.count += count
				}
			}
		}
	}
	return rows.Err()
}

// scaleForecast keeps amounts in quota nanounits. All inputs come from a
// validated subscription snapshot; the result never feeds admission or billing.
func scaleForecast(a Dec, mul, div int64) Dec {
	n := new(big.Int).Mul(a.int(), big.NewInt(mul))
	return Dec{n.Quo(n, big.NewInt(div))}
}

func (h *usageHistory) predict(start, now time.Time) *UsageForecast {
	f := &UsageForecast{AsOf: now, Through: h.end}
	remaining := MustDec(h.view.Remaining)
	until := h.end.Sub(now)
	if until <= 0 || remaining.Sign() <= 0 {
		return nil
	}
	unit := 24 * time.Hour
	var rate Dec
	var pattern [historyHours]Dec
	if h.rule.Window.Kind == WindowSession && h.rule.dur <= 12*time.Hour ||
		h.rule.Window.Kind == WindowPeriod && h.rule.dur <= 12*time.Hour {
		// For a new session, never count spending in the preceding session
		// as this session's pace. Wait out the first few bursty minutes.
		elapsed := now.Sub(*h.view.WindowStart)
		current := MustDec(h.view.Used)
		if elapsed < 15*time.Minute || h.hours[0].count < 3 || current.Sign() <= 0 {
			return f
		}
		unit = time.Hour
		rate = scaleForecast(current, int64(unit), int64(elapsed))
		if elapsed >= unit {
			rate = scaleForecast(rate.Add(h.hours[0].units.Mul(DecInt(2))), 1, 3)
		}
	} else {
		// Include quiet hours. A brief evening burst should not be extrapolated
		// to every hour of the week. Require two distinct active days.
		f.Days = min(7, int(now.Sub(start)/unit))
		var total Dec
		var byHour [24]Dec
		active, count := 0, 0
		for d := 0; d < f.Days; d++ {
			before := count
			for slot := range byHour {
				b := h.hours[d*24+slot]
				byHour[slot] = byHour[slot].Add(b.units)
				total = total.Add(b.units)
				count += b.count
			}
			if count > before {
				active++
			}
		}
		if active < 2 || count < 5 || total.Sign() <= 0 {
			return f
		}
		rate = scaleForecast(total, 1, int64(f.Days))
		// Hours are stored newest first. Blend same-hour demand with a
		// uniform baseline and, after a week, the same weekday last week.
		mean := scaleForecast(rate, 1, 24)
		for i := range pattern {
			sameHour := scaleForecast(byHour[23-i%24], 1, int64(f.Days))
			weekday := sameHour
			if f.Days == 7 {
				weekday = h.hours[historyHours-1-i].units
			}
			pattern[i] = scaleForecast(mean.Add(sameHour).Add(sameHour).Add(weekday), 1, 4)
		}
	}
	if rate.Sign() <= 0 {
		return f
	}
	f.Rate = rate.String()
	f.Budget = scaleForecast(remaining, int64(unit), int64(until)).Add(h.rule.accrued(unit)).String()
	// Refill Flow only as time passes, stopping at capacity. An early
	// interruption matters even if the balance would recover by the end.
	for elapsed := time.Duration(0); elapsed < until; {
		step := until - elapsed
		demand := rate
		if unit != time.Hour && elapsed < 31*24*time.Hour {
			step = min(step, time.Hour)
			demand = pattern[int(elapsed/time.Hour)%historyHours]
		} else {
			demand = scaleForecast(demand, 1, int64(unit/time.Hour))
		}
		net := scaleForecast(demand.Sub(h.rule.rate), int64(step), int64(time.Hour))
		if net.Cmp(remaining) >= 0 {
			n := new(big.Int).Mul(remaining.int(), big.NewInt(int64(step)))
			at := now.Add(elapsed + time.Duration(n.Quo(n, net.int()).Int64()))
			if at.Before(h.end) {
				f.ExhaustsAt = &at
			}
			remaining = Dec{}
			break
		}
		remaining = remaining.Sub(net)
		if remaining.Cmp(h.rule.limit) > 0 {
			remaining = h.rule.limit
		}
		elapsed += step
	}
	f.Left = remaining.String()
	return f
}
