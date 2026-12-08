package subscription

import (
	"context"
	"github.com/google/uuid"
	"omnigate/internal/platform/db"
	"time"
)

// Also picks up new users placed in a group by the identity provider.
const needsGroupCycle = ` FROM users u JOIN group_plans gp ON gp.group_id=u.group_id
 JOIN plans p ON p.id=gp.plan_id AND p.status='active'
 LEFT JOIN subscriptions s ON s.benefit_group_id=u.group_id AND s.user_id=u.id AND s.plan_id=gp.plan_id
 WHERE u.id IN (SELECT id FROM workspace_group_recipients) AND u.status='active' AND (s.id IS NULL OR (s.status='active' AND s.ends_at <= $1))
 AND NOT EXISTS(SELECT 1 FROM group_applications a WHERE a.group_id=u.group_id AND a.user_id=u.id AND a.status='approved' AND a.valid_until <= $1)`

func settlementSubscription(ctx context.Context, q db.Querier, id uuid.UUID, at time.Time, lock bool) (*Subscription, error) {
	sub, err := getSub(ctx, q, id, lock)
	if err != nil || sub.BenefitGroupID == nil || !dbTime(at).Before(sub.StartsAt) {
		return sub, err
	}
	// Quota belongs to the cycle in which the request started, including journal replays.
	err = q.QueryRow(ctx, `SELECT starts_at,ends_at,rules FROM group_subscription_cycles WHERE subscription_id=$1 AND starts_at<=$2 AND ends_at>$2 ORDER BY starts_at DESC LIMIT 1`, id, dbTime(at)).Scan(&sub.StartsAt, &sub.EndsAt, &sub.Rules)
	if db.IsNoRows(err) {
		return sub, nil
	}
	return sub, err
}

func (s *Service) ensureGroupCycle(ctx context.Context, uid uuid.UUID, now time.Time) error {
	var due bool
	if err := s.pool.QueryRow(ctx, "SELECT EXISTS(SELECT 1"+needsGroupCycle+" AND u.id=$2)", now, uid).Scan(&due); err != nil || !due {
		return err
	}
	return s.advanceGroupMember(ctx, uid, now)
}
func (s *Service) advanceGroupMember(ctx context.Context, uid uuid.UUID, now time.Time) error {
	return db.InTx(ctx, s.pool, func(tx db.Tx) error {
		if err := LockUser(ctx, tx, uid); err != nil {
			return err
		}
		var gid uuid.UUID
		if err := tx.QueryRow(ctx, `SELECT group_id FROM users WHERE id=$1 FOR UPDATE`, uid).Scan(&gid); err != nil {
			return err
		}
		return SyncMemberBenefits(ctx, tx, uid, gid, dbTime(now))
	})
}
func (s *Service) RefreshGroupCycles(ctx context.Context, now time.Time) error {
	rows, err := s.pool.Query(ctx, "SELECT DISTINCT u.id"+needsGroupCycle, now)
	if err != nil {
		return err
	}
	ids, err := db.CollectRows[uuid.UUID](rows)
	if err != nil {
		return err
	}
	for _, id := range ids {
		if err := s.advanceGroupMember(ctx, id, now); err != nil {
			return err
		}
	}
	return nil
}
