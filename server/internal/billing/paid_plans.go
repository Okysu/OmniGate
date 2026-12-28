package billing

import (
	"context"
	"time"

	"github.com/google/uuid"

	"omnigate/internal/platform/db"
)

type paidPlanSet map[uuid.UUID]bool

// Campaigns and the store use the same proof of payment. A renewal can
// keep the original grant source. An order for an expired subscription or
// for the plan before an upgrade must not qualify the current one.
func activePaidPlans(ctx context.Context, q db.Querier, user uuid.UUID, now time.Time, lockIDs []uuid.UUID) (paidPlanSet, error) {
	query := `SELECT s.plan_id FROM subscriptions s
		WHERE s.user_id=$1 AND s.status='active' AND s.starts_at <= $2 AND s.ends_at > $2
		AND s.benefit_group_id IS NULL AND EXISTS (
			SELECT 1 FROM plan_purchases p WHERE p.user_id=s.user_id
			AND p.subscription_id=s.id AND p.plan_id=s.plan_id AND p.price_nano > 0
		)`
	args := []any{user, now}
	// Checkout holds the user and target plan locks. Keep qualifying rows
	// stable through payment, without locking unrelated subscriptions.
	if len(lockIDs) != 0 {
		query += " AND s.plan_id = ANY($3) ORDER BY s.id FOR SHARE OF s"
		args = append(args, lockIDs)
	}
	rows, err := q.Query(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	plans := paidPlanSet{}
	for rows.Next() {
		var id uuid.UUID
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		plans[id] = true
	}
	return plans, rows.Err()
}

func (paid paidPlanSet) matches(ids []uuid.UUID) bool {
	if len(ids) == 0 { // A paidActive campaign with no plan filter accepts any paid plan.
		return len(paid) > 0
	}
	for _, id := range ids {
		if paid[id] {
			return true
		}
	}
	return false
}
