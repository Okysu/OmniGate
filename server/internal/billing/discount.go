package billing

import (
	"context"
	"slices"
	"time"

	"github.com/google/uuid"
	"omnigate/internal/identity"
	"omnigate/internal/money"
	"omnigate/internal/platform/db"
	"omnigate/internal/subscription"
)

// Cap the subsidy even if a plan's list price changes after publication.
func discountPrice(price money.Amount) money.Amount {
	return price - min(price/20, money.MustParse("4.95"))
}
func discountFor(offers []*Campaign, plan uuid.UUID) *Campaign {
	for _, c := range offers {
		if slices.Contains(c.Trigger.PlanIDs, plan) {
			return c
		}
	}
	return nil
}

// Quote without locks. At checkout lock in stable order before checking prior
// use across linked workspaces, so the last slot cannot be sold twice.
func (s *Service) purchaseDiscounts(ctx context.Context, q db.Querier, user uuid.UUID, now time.Time, lock bool) ([]*Campaign, error) {
	query := `SELECT ` + campaignCols + ` FROM benefit_campaigns WHERE status='active' AND stock>0 AND starts_at<=$1 AND ends_at>$1 AND conditions LIKE '%"newDiscount"%' ORDER BY id`
	if lock {
		query += " FOR UPDATE"
	}
	rows, err := q.Query(ctx, query, now)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var candidates, offers []*Campaign
	for rows.Next() {
		c, e := scanCampaign(rows)
		if e != nil {
			return nil, e
		}
		if c.Trigger != nil && c.Trigger.Kind == "newDiscount" {
			candidates = append(candidates, c)
		}
	}
	rows.Close()
	if err = rows.Err(); err != nil {
		return nil, err
	}
	for _, c := range candidates {
		var used bool
		if err = q.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM benefit_claims WHERE campaign_id=$1 AND user_id IN `+identity.WorkspaceIDs("$2")+`)`, c.ID, user).Scan(&used); err != nil {
			return nil, err
		}
		if used {
			continue
		}
		users, _, e := subscription.AudienceUsers(ctx, q, c.Conditions, now, []uuid.UUID{user})
		if e != nil {
			return nil, e
		}
		if len(users) > 0 {
			offers = append(offers, c)
		}
	}
	return offers, nil
}
