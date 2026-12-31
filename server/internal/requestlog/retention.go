package requestlog

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"omnigate/internal/platform/db"
)

// PruneResult describes one retention run.
type PruneResult struct {
	Cutoff            time.Time
	DroppedPartitions []string
	DeletedRows       int64
}

// Prune enforces a retention of days (0 = keep everything). The usage of
// removed logs is kept in usage_daily, in the same transaction. On PostgreSQL
// monthly partitions lying entirely before the cutoff are dropped, and older
// rows in the boundary partition (and the default partition) are deleted; on
// SQLite (one table) old rows are deleted. The cutoff is computed in Go so no
// interval arithmetic is needed in SQL.
func Prune(ctx context.Context, pool *db.DB, now time.Time, days int) (PruneResult, error) {
	if days <= 0 {
		return PruneResult{}, nil
	}
	res := PruneResult{Cutoff: now.UTC().Add(-time.Duration(days) * 24 * time.Hour)}
	if pool.Dialect() == db.Postgres {
		if err := dropPartitions(ctx, pool, &res); err != nil {
			return res, err
		}
	}
	return res, archiveRows(ctx, pool, &res)
}

// dropPartitions drops the monthly partitions that end before the cutoff.
func dropPartitions(ctx context.Context, pool *db.DB, res *PruneResult) error {
	rows, err := pool.Query(ctx, `SELECT c.relname FROM pg_inherits i JOIN pg_class c ON c.oid = i.inhrelid
		WHERE i.inhparent = 'request_logs'::regclass`)
	if err != nil {
		return err
	}
	names, err := db.CollectRows[string](rows)
	if err != nil {
		return err
	}
	for _, name := range names {
		var y, m int
		if n, err := fmt.Sscanf(name, "request_logs_y%4dm%2d", &y, &m); err != nil || n != 2 || m < 1 || m > 12 ||
			name != fmt.Sprintf("request_logs_y%04dm%02d", y, m) {
			continue // the default partition or a foreign table
		}
		end := time.Date(y, time.Month(m), 1, 0, 0, 0, 0, time.UTC).AddDate(0, 1, 0)
		if end.After(res.Cutoff) {
			continue
		}
		if err := dropPartition(ctx, pool, name, res); err != nil {
			return fmt.Errorf("drop partition %s: %w", name, err)
		}
	}
	return nil
}

// dropPartition archives and drops one partition. name must be a safe identifier.
func dropPartition(ctx context.Context, pool *db.DB, name string, res *PruneResult) error {
	dropped := false
	err := db.InTx(ctx, pool, func(tx db.Tx) error {
		// Hold back writers, so that no late log is dropped without being counted.
		if _, err := tx.Exec(ctx, `LOCK TABLE request_logs IN SHARE ROW EXCLUSIVE MODE`); err != nil {
			return err
		}
		var exists bool
		if err := tx.QueryRow(ctx, `SELECT to_regclass($1) IS NOT NULL`, name).Scan(&exists); err != nil || !exists {
			return err // another instance was faster
		}
		for _, archive := range []func(db.Dialect, string, string) string{archiveSQL, archiveHoursSQL} {
			if _, err := tx.Exec(ctx, archive(db.Postgres, `"`+name+`"`, "")); err != nil {
				return err
			}
		}
		_, err := tx.Exec(ctx, `DROP TABLE "`+name+`"`)
		dropped = err == nil
		return err
	})
	if err == nil && dropped {
		res.DroppedPartitions = append(res.DroppedPartitions, name)
	}
	return err
}

// RunRetention applies the retention setting once at start and then daily.
//
// extra jobs run on the same daily schedule (e.g. notification retention).
func RunRetention(ctx context.Context, pool *db.DB, log *slog.Logger, days func(context.Context) int, extra ...func(context.Context, time.Time)) {
	t := time.NewTicker(24 * time.Hour)
	defer t.Stop()
	for {
		for _, f := range extra {
			f(ctx, time.Now().UTC())
		}
		res, err := Prune(ctx, pool, time.Now(), days(ctx))
		switch {
		case err != nil && ctx.Err() == nil:
			log.Error("request log retention failed", "err", err)
		case len(res.DroppedPartitions) > 0 || res.DeletedRows > 0:
			log.Info("request log retention applied", "cutoff", res.Cutoff, "dropped_partitions", res.DroppedPartitions,
				"deleted_rows", res.DeletedRows)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}
