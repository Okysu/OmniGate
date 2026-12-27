package subscription

import (
	"context"
	"math/big"
	"time"

	"github.com/google/uuid"
	"omnigate/internal/platform/db"
)

// Accrual measured from a fixed origin avoids losing fractional nanounits
// every time a high-frequency user settles a request.
func (c *compiledRule) accrued(elapsed time.Duration) Dec {
	n := new(big.Int).Mul(c.rate.int(), big.NewInt(int64(elapsed)))
	return Dec{n.Quo(n, big.NewInt(int64(time.Hour)))}
}

// used is the deficit from capacity. Retain any concurrent overspend until
// it recovers, but never bank unused recovery above capacity.
func (c *compiledRule) flowState(start, now time.Time, rows []usageRow) ruleState {
	ws, end := periodWindow(start, c.dur, now)
	last, used := ws, Dec{}
	if ws.Equal(start) {
		used = c.limit.Sub(c.initial)
	}
	for _, row := range rows {
		if row.start.Equal(ws) {
			last, used = row.updated, row.used
			break
		}
	}
	if now.After(last) {
		used = maxDec(Dec{}, used.Sub(c.accrued(now.Sub(ws)).Sub(c.accrued(last.Sub(ws)))))
	}
	st := ruleState{limit: c.limit, used: used, windowStart: &ws, resetsAt: &end, exceeded: used.Cmp(c.limit) >= 0}
	if st.exceeded {
		// Earliest time at which at least one nanounit is available.
		target := used.Sub(c.limit).Add(DecNano(1)).Add(c.accrued(max(last.Sub(ws), now.Sub(ws))))
		n := new(big.Int).Mul(target.int(), big.NewInt(int64(time.Hour)))
		n.Add(n, new(big.Int).Sub(c.rate.int(), big.NewInt(1))).Quo(n, c.rate.int())
		retry := end
		if n.IsInt64() && n.Int64() < int64(c.dur) {
			retry = ws.Add(time.Duration(n.Int64()))
		}
		st.retryAt = &retry
	}
	return st
}

// Called under the subscription row lock, after request id deduplication.
func writeFlow(ctx context.Context, q db.Querier, id uuid.UUID, rule string, ws time.Time, used Dec, at time.Time) error {
	_, err := q.Exec(ctx, `INSERT INTO quota_usage (subscription_id,rule_id,window_start,used,updated_at)
 VALUES ($1,$2,$3,$4,$5) ON CONFLICT (subscription_id,rule_id,window_start)
 DO UPDATE SET used=EXCLUDED.used,updated_at=EXCLUDED.updated_at`, id, rule, ws, used.String(), at)
	return err
}
