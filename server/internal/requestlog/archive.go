package requestlog

import (
	"context"
	"strings"

	"github.com/google/uuid"
	"omnigate/internal/clientdetect"
	"omnigate/internal/platform/db"
)

// usageSums are the additive columns of usage_daily and what one request log
// adds to each of them.
var usageSums = []struct{ col, log string }{
	{"requests", "1"},
	{"errors", "CASE WHEN status_code BETWEEN 500 AND 599 THEN 1 ELSE 0 END"},
	{"rejected", "CASE WHEN status_code BETWEEN 400 AND 499 THEN 1 ELSE 0 END"},
	{"input_tokens", "input_tokens"}, {"output_tokens", "output_tokens"},
	{"cache_read_tokens", "cache_read_tokens"}, {"cache_write_tokens", "cache_write_tokens"}, {"reasoning_tokens", "reasoning_tokens"},
	{"images", "image_count"},
	{"cost_nano", "cost_nano"}, {"charge_nano", "charge_nano"}, {"quota_charge_nano", "quota_charge_nano"},
}

const usageKeys = "user_id, day, key_id, model, channel_id, client"

// logUsageKeys is usageKeys of a request log. Unknown ids are stored as the
// zero UUID, since NULL would never match an existing row.
func logUsageKeys(d db.Dialect) string {
	id := func(col string) string { return "COALESCE(" + col + ", '" + uuid.Nil.String() + "') AS " + col }
	return id("user_id") + ", " + d.DateUTC("started_at") + " AS day, " + id("key_id") + ", model, " + id("channel_id") +
		", COALESCE(client, '" + clientdetect.Unknown + "') AS client"
}

// logUsageRows is a query of request_logs with the columns of usage_daily, one row
// per model request; the caller adds further conditions with AND.
func logUsageRows(d db.Dialect, from string) string {
	cols := make([]string, len(usageSums))
	for i, s := range usageSums {
		cols[i] = s.log + " AS " + s.col
	}
	return "SELECT " + logUsageKeys(d) + ", " + strings.Join(cols, ", ") + " FROM " + from + " l WHERE " + modelRequest
}

// archiveSQL adds the usage of the logs in from to usage_daily.
func archiveSQL(d db.Dialect, from, cond string) string {
	var cols, sums, sets []string
	for _, s := range usageSums {
		cols = append(cols, s.col)
		sum := "sum(" + s.col + ")"
		if d == db.Postgres {
			sum += "::bigint"
		}
		sums = append(sums, sum)
		sets = append(sets, s.col+" = usage_daily."+s.col+" + excluded."+s.col)
	}
	return "INSERT INTO usage_daily (" + usageKeys + ", " + strings.Join(cols, ", ") + ") SELECT " + usageKeys + ", " + strings.Join(sums, ", ") +
		" FROM (" + logUsageRows(d, from) + cond + ") u WHERE true GROUP BY " + usageKeys +
		" ON CONFLICT (" + usageKeys + ") DO UPDATE SET " + strings.Join(sets, ", ")
}

// activeHours is a query of request_logs with the columns of usage_hours, one
// row per successful model request.
func activeHours(d db.Dialect, from string) string {
	return "SELECT user_id, " + d.DateUTC("started_at") + " AS day, " + d.HourUTC("started_at") +
		" AS hour, 1 AS requests, input_tokens + output_tokens + cache_read_tokens + cache_write_tokens AS tokens FROM " + from +
		" l WHERE " + modelRequest + " AND status_code < 400 AND user_id IS NOT NULL"
}

func archiveHoursSQL(d db.Dialect, from, cond string) string {
	return "INSERT INTO usage_hours (user_id, day, hour, requests, tokens) SELECT user_id, day, hour, CAST(sum(requests) AS bigint), CAST(sum(tokens) AS bigint) FROM (" +
		activeHours(d, from) + cond + ") u WHERE true GROUP BY user_id, day, hour ON CONFLICT (user_id, day, hour) DO UPDATE SET " +
		"requests = usage_hours.requests + excluded.requests, tokens = usage_hours.tokens + excluded.tokens"
}

// archiveRows deletes the logs before the cutoff after adding their usage to
// usage_daily, both or neither.
func archiveRows(ctx context.Context, pool *db.DB, res *PruneResult) error {
	if pool.Dialect() == db.Postgres {
		// One statement: exactly the deleted rows are added, also when a late
		// log is written or another instance prunes at the same time.
		return pool.QueryRow(ctx, "WITH gone AS (DELETE FROM request_logs WHERE started_at < $1 RETURNING *), kept AS ("+
			archiveSQL(db.Postgres, "gone", "")+"), hours AS ("+archiveHoursSQL(db.Postgres, "gone", "")+") SELECT count(*) FROM gone", res.Cutoff).Scan(&res.DeletedRows)
	}
	return db.InTx(ctx, pool, func(tx db.Tx) error {
		// SQLite has a single writer, so no log can appear in between.
		for _, archive := range []func(db.Dialect, string, string) string{archiveSQL, archiveHoursSQL} {
			if _, err := tx.Exec(ctx, archive(db.SQLite, "request_logs", " AND started_at < $1"), res.Cutoff); err != nil {
				return err
			}
		}
		tag, err := tx.Exec(ctx, `DELETE FROM request_logs WHERE started_at < $1`, res.Cutoff)
		if err == nil {
			res.DeletedRows = tag.RowsAffected()
		}
		return err
	})
}
