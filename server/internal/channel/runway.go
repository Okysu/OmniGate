package channel

import (
	"context"
	"time"

	"github.com/google/uuid"

	"omnigate/internal/authz"
	"omnigate/internal/identity"
	"omnigate/internal/money"
	"omnigate/internal/platform/db"
)

// Record only balance samples returned by the channel plugin. Request sell
// prices and subscription usage are not interchangeable with supplier costs.
const (
	balanceHistory = 24 * time.Hour
	balanceMaxAge  = 2 * time.Hour
)

type balanceSample struct {
	at        time.Time
	currency  string
	amount    money.Amount
	available bool
}

func saveBalanceSample(ctx context.Context, q db.Querier, version uuid.UUID, r BalanceReading) error {
	amount, err := money.Parse(r.Total)
	if err != nil {
		return err
	}
	_, err = q.Exec(ctx, `INSERT INTO channel_balance_samples(channel_id,plugin_version_id,bucket_at,fetched_at,currency,balance_nano,available)
		VALUES($1,$2,$3,$4,$5,$6,$7)
		ON CONFLICT(channel_id,bucket_at) DO UPDATE SET plugin_version_id=excluded.plugin_version_id,
		fetched_at=excluded.fetched_at,currency=excluded.currency,balance_nano=excluded.balance_nano,available=excluded.available
		WHERE excluded.fetched_at > channel_balance_samples.fetched_at`,
		r.ChannelID, version, r.FetchedAt.Truncate(5*time.Minute), r.FetchedAt, r.Currency, int64(amount), r.Available)
	if err != nil {
		return err
	}
	_, err = q.Exec(ctx, "DELETE FROM channel_balance_samples WHERE channel_id=$1 AND bucket_at<$2", r.ChannelID, r.FetchedAt.Add(-balanceHistory))
	return err
}

func balanceSamples(ctx context.Context, q db.Querier, id, version uuid.UUID, now time.Time) ([]balanceSample, error) {
	rows, err := q.Query(ctx, `SELECT fetched_at,currency,balance_nano,available FROM channel_balance_samples
		WHERE channel_id=$1 AND plugin_version_id=$2 AND fetched_at>=$3 ORDER BY bucket_at`, id, version, now.Add(-balanceHistory))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var samples []balanceSample
	for rows.Next() {
		var sample balanceSample
		var amount int64
		if err := rows.Scan(&sample.at, &sample.currency, &amount, &sample.available); err != nil {
			return nil, err
		}
		sample.amount = money.Amount(amount)
		samples = append(samples, sample)
	}
	return samples, rows.Err()
}

// Use the fastest observed hour in the last day, not a single 5-minute
// burst. Ignore top-ups, gaps and currency switches. Reserve 10% for
// outstanding requests. nil indicates insufficient evidence for a forecast.
func runwayHours(samples []balanceSample, now time.Time) *float64 {
	if len(samples) < 2 {
		return nil
	}
	last := samples[len(samples)-1]
	if !last.available || last.at.After(now) || now.Sub(last.at) > balanceMaxAge {
		return nil
	}
	var peak, spent float64
	start := 0
	for i := 1; i < len(samples); i++ {
		a, b := samples[i-1], samples[i]
		if !a.available || !b.available || a.currency != last.currency || b.currency != last.currency || b.at.Sub(a.at) > balanceMaxAge {
			start, spent = i, 0
			continue
		}
		spent += max(0, float64(a.amount)-float64(b.amount))
		for start+1 < i && b.at.Sub(samples[start+1].at) >= time.Hour {
			spent -= max(0, float64(samples[start].amount)-float64(samples[start+1].amount))
			start++
		}
		if span := b.at.Sub(samples[start].at); span >= time.Hour {
			peak = max(peak, spent/span.Hours())
		}
	}
	if peak <= 0 {
		return nil
	}
	hours := max(0, 0.9*float64(last.amount)/peak-now.Sub(last.at).Hours())
	return &hours
}

// Only platform-wide channels explicitly monitored by the operator can
// pause activations. Never let a user's private route affect other accounts.
func WeeklyFlexSupply(ctx context.Context, q db.Querier, models []string, now time.Time) (bool, error) {
	sql := `SELECT c.id,c.plugin_version_id,c.alert_balance_below FROM channels c JOIN users u ON u.id=c.owner_id
		WHERE c.status='enabled' AND c.scope=$1 AND u.role IN ($2,$3) AND c.alert_balance_below IS NOT NULL`
	args := []any{string(authz.ScopeGlobal), string(identity.RoleChannelAdmin), string(identity.RoleSystemAdmin)}
	if len(models) > 0 {
		sql += ` AND EXISTS (SELECT 1 FROM channel_models m WHERE m.channel_id=c.id AND m.model = ANY($4))`
		args = append(args, models)
	}
	rows, err := q.Query(ctx, sql, args...)
	if err != nil {
		return false, err
	}
	type monitored struct {
		id        uuid.UUID
		version   *uuid.UUID
		threshold string
	}
	var channels []monitored
	for rows.Next() {
		var c monitored
		if err := rows.Scan(&c.id, &c.version, &c.threshold); err != nil {
			rows.Close()
			return false, err
		}
		channels = append(channels, c)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return false, err
	}
	for _, c := range channels {
		if c.version == nil {
			return false, nil
		}
		samples, err := balanceSamples(ctx, q, c.id, *c.version, now)
		if err != nil {
			return false, err
		}
		if len(samples) == 0 {
			return false, nil
		}
		last := samples[len(samples)-1]
		if !last.available || last.at.After(now) || now.Sub(last.at) > balanceMaxAge || last.amount <= 0 || BalanceLow(last.amount.String(), &c.threshold) {
			return false, nil
		}
		if hours := runwayHours(samples, now); hours != nil && *hours < 6 {
			return false, nil
		}
	}
	return true, nil
}
