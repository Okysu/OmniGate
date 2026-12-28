package billing

import (
	"context"
	"slices"
	"time"

	"github.com/google/uuid"

	"omnigate/internal/platform/db"
	"omnigate/internal/subscription"
)

// Only public plan names are included in the personalized offer. Historical
// orders and live subscriptions still count after a plan is taken off sale.
type PurchaseRequirementView struct {
	Kind         string   `json:"kind,omitempty"`
	Met          bool     `json:"met"`
	PlanMet      bool     `json:"planMet"`
	MemberLevels []int    `json:"memberLevels,omitempty"`
	CurrentLevel *int     `json:"currentLevel,omitempty"`
	QuotaMode    string   `json:"quotaMode,omitempty"`
	PlanNames    []string `json:"planNames"`
	Count        int      `json:"count,omitempty"`
	Progress     int      `json:"progress,omitempty"`
}

// One checker per request. A catalog of many add-ons needs at most one
// query per kind of payment evidence. Checkout always uses a fresh checker.
type purchaseChecker struct {
	level  *int
	live   []*subscription.Subscription
	names  map[uuid.UUID]string
	paid   paidPlanSet
	orders map[uuid.UUID]int
}

func (c *purchaseChecker) offer(ctx context.Context, q db.Querier, user uuid.UUID, now time.Time, p *subscription.Plan, checkout bool) (*subscription.Plan, *PurchaseRequirementView, error) {
	v, err := c.check(ctx, q, user, now, p.PurchaseRequirement, checkout)
	if err != nil || len(p.PurchaseRequirement.LevelLimits) == 0 {
		return p, v, err
	}
	quoted, applied := p.AtLevel(c.level)
	v.QuotaMode = "base"
	if applied {
		v.QuotaMode = "level"
	}
	return quoted, v, nil
}

func (c *purchaseChecker) check(ctx context.Context, q db.Querier, user uuid.UUID, now time.Time, req subscription.PurchaseRequirement, checkout bool) (*PurchaseRequirementView, error) {
	if req.Kind == "" && len(req.MemberLevels) == 0 && len(req.LevelLimits) == 0 {
		return nil, nil
	}
	v := &PurchaseRequirementView{Kind: req.Kind, Count: req.Count, PlanNames: []string{}, MemberLevels: req.MemberLevels}
	if len(req.MemberLevels) > 0 || len(req.LevelLimits) > 0 {
		v.CurrentLevel = c.level
	}
	for _, id := range req.PlanIDs {
		if name, ok := c.names[id]; ok {
			v.PlanNames = append(v.PlanNames, name)
		}
	}
	switch req.Kind {
	case "":
		v.PlanMet = true
	case subscription.RequireActive:
		for _, sub := range c.live {
			if !slices.Contains(req.PlanIDs, sub.PlanID) {
				continue
			}
			if checkout {
				// An administrator may have cancelled the source since preview.
				current, err := subscription.GetSubTx(ctx, q, sub.ID, true)
				if err != nil {
					return nil, err
				}
				if current.StatusAt(now) != subscription.StatusActive || current.PlanID != sub.PlanID || now.Before(current.StartsAt) {
					continue
				}
			}
			v.PlanMet = true
			break
		}
	case subscription.RequirePaidActive:
		if c.paid == nil {
			var lockIDs []uuid.UUID
			if checkout {
				lockIDs = req.PlanIDs
			}
			paid, err := activePaidPlans(ctx, q, user, now, lockIDs)
			if err != nil {
				return nil, err
			}
			c.paid = paid
		}
		v.PlanMet = len(req.PlanIDs) > 0 && c.paid.matches(req.PlanIDs)
	case subscription.RequirePurchases:
		if c.orders == nil {
			rows, err := q.Query(ctx, `SELECT plan_id, count(*) FROM plan_purchases
				WHERE user_id=$1 AND action IN ('new','renew') AND price_nano>0 AND created_at <= $2
				GROUP BY plan_id`, user, now)
			if err != nil {
				return nil, err
			}
			defer rows.Close()
			c.orders = map[uuid.UUID]int{}
			for rows.Next() {
				var id uuid.UUID
				var n int
				if err := rows.Scan(&id, &n); err != nil {
					return nil, err
				}
				c.orders[id] = n
			}
			if err := rows.Err(); err != nil {
				return nil, err
			}
		}
		for _, id := range req.PlanIDs {
			v.Progress += c.orders[id]
		}
		v.PlanMet = req.Count > 0 && v.Progress >= req.Count
	}
	v.Met = v.PlanMet && (len(req.MemberLevels) == 0 || c.level != nil && slices.Contains(req.MemberLevels, *c.level))
	return v, nil
}
