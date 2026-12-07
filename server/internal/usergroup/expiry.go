package usergroup

import (
	"context"
	"github.com/google/uuid"
	"omnigate/internal/platform/db"
	"time"
)

func (s *Service) ExpireMemberships(ctx context.Context, now time.Time) error {
	rows, err := s.pool.Query(ctx, `SELECT group_id,user_id FROM group_applications WHERE status='approved' AND valid_until <= $1 ORDER BY group_id,user_id`, now)
	if err != nil {
		return err
	}
	type member struct{ group, user uuid.UUID }
	var due []member
	for rows.Next() {
		var m member
		if err = rows.Scan(&m.group, &m.user); err != nil {
			rows.Close()
			return err
		}
		due = append(due, m)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	for _, m := range due {
		var c *Change
		err := db.InTx(ctx, s.pool, func(tx db.Tx) error {
			if err := lockGroup(ctx, tx, m.group); err != nil {
				return err
			}
			tag, err := tx.Exec(ctx, `UPDATE group_applications SET status='revoked',updated_at=$3 WHERE group_id=$1 AND user_id=$2 AND status='approved' AND valid_until <= $3`, m.group, m.user, now)
			if err != nil || tag.RowsAffected() == 0 {
				return err
			}
			def, err := exitTarget(ctx, tx, m.group, m.user)
			if err != nil || def == uuid.Nil {
				return err
			}
			c, err = s.moveTx(ctx, tx, nil, m.user, def, Meta{}, now)
			return err
		})
		if err != nil {
			return err
		}
		s.afterMove(ctx, c)
	}
	return nil
}
