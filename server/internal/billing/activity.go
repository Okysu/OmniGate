package billing

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"omnigate/internal/apperr"
	"omnigate/internal/identity"
	"omnigate/internal/money"
	"omnigate/internal/platform/db"
	"omnigate/internal/subscription"
)

// Kept in the existing conditions JSON; the shared audience filter stays independent.
type activityConditions struct {
	CampaignConditions
	Trigger *ActivityTrigger `json:"trigger,omitempty"`
}
type ActivityTrigger struct {
	IncludeHistory bool        `json:"includeHistory,omitempty"`
	Kind           string      `json:"kind"`
	Amount         string      `json:"amount,omitempty"`
	Count          int         `json:"count,omitempty"`
	PlanIDs        []uuid.UUID `json:"planIds,omitempty"`
	Auto           bool        `json:"auto"`
	Exclusive      string      `json:"exclusive,omitempty"`
}

var activityNames = map[string]string{
	"newDiscount":   "新购 95 折（每单最多减 4.95）",
	"firstRecharge": "首次余额充值", "recharge": "单笔余额充值", "totalRecharge": "累计余额充值",
	"firstPurchase": "首次付费购买", "new": "新购套餐", "renew": "续费套餐", "upgrade": "升级套餐", "purchase": "付费购买（含续费、升级）",
	"paidActive": "领取时持有付费套餐", "active": "活动开始时持有套餐", "continuous": "连续持有有效套餐",
}

func (t *ActivityTrigger) recharge() bool {
	return strings.Contains(strings.ToLower(t.Kind), "recharge")
}
func (t *ActivityTrigger) label() string {
	label := activityNames[t.Kind]
	if t.IncludeHistory {
		label = "开站以来" + label
	}
	if t.Kind == "totalRecharge" && t.IncludeHistory && t.Amount == "0.000000001" {
		return "开站以来有实际余额充值"
	}
	if t.recharge() {
		return label + " ≥ $" + t.Amount
	}
	if t.Kind == "continuous" {
		return fmt.Sprintf("%s满 %d 天", label, t.Count)
	}
	if t.Count > 1 {
		return fmt.Sprintf("%s满 %d 次", label, t.Count)
	}
	return label
}
func (c *Campaign) validateActivity(price money.Amount) error {
	t := c.Trigger
	discount := t != nil && t.Kind == "newDiscount"
	if discount != slices.ContainsFunc(c.rewardItems(), func(r CampaignRewardItem) bool { return r.Type == "discount" }) || (discount && (len(c.Rewards) != 1 || c.RewardType != "bundle" || t.Auto || t.Count != 1 || len(t.PlanIDs) == 0 || t.Exclusive != "" || c.PerUserLimit != 1 || c.Stock < 0 || c.EndsAt == nil)) {
		return apperr.Validation("新购折扣须单独配置，限定套餐、库存和结束时间，每人一次，仅结算时使用", nil)
	}
	if t == nil {
		return nil
	}
	if t.IncludeHistory && t.Kind != "totalRecharge" {
		return apperr.Validation("仅累计余额充值支持计入历史充值", nil)
	}
	if activityNames[t.Kind] == "" || c.Conditions.MinPaidInvitees != 0 || c.StartsAt == nil || price != 0 {
		return apperr.Validation("触发活动须指定开始时间、有效触发条件和免费奖励，不能与星火门槛混用", nil)
	}
	t.Exclusive = strings.TrimSpace(t.Exclusive)
	if len([]rune(t.Exclusive)) > 50 || len(t.PlanIDs) > 50 || slices.Contains(t.PlanIDs, uuid.Nil) {
		return apperr.Validation("互斥组或触发套餐无效", nil)
	}
	if t.recharge() {
		a, err := money.Parse(t.Amount)
		if err != nil || a <= 0 || len(t.PlanIDs) > 0 || t.Count != 0 {
			return apperr.Validation("请输入正数充值门槛，充值活动不支持限定套餐或次数", nil)
		}
		t.Amount = a.String()
	} else if t.Amount != "" || t.Count < 1 || t.Count > 3650 || ((t.Kind == "firstPurchase" || t.Kind == "paidActive" || t.Kind == "active") && t.Count != 1) {
		return apperr.Validation("请检查触发次数或连续天数", nil)
	}
	if c.PerUserLimit > 1 && (strings.HasPrefix(t.Kind, "first") || t.Kind == "paidActive" || t.Kind == "active" || t.Kind == "continuous" || t.Exclusive != "") {
		return apperr.Validation("首次、持有或互斥活动每人只能领取一次", nil)
	}
	return nil
}

// History changes the measurement window only. Claim dates and limits still apply.
func (c *Campaign) rechargeStart() time.Time {
	if c.Trigger.IncludeHistory {
		return time.Unix(0, 0).UTC()
	}
	return c.StartsAt.UTC()
}

// Only posted wallet redemptions in this workspace count, never reward credits.
func (c *Campaign) rechargeTotal(ctx context.Context, q db.Querier, user uuid.UUID, now time.Time) (money.Amount, error) {
	var n int64
	err := q.QueryRow(ctx, `SELECT COALESCE(SUM(l.amount_nano),0)
 FROM redemptions d JOIN redeem_batches b ON b.id=d.batch_id AND b.kind='wallet_credit'
 JOIN ledger_entries l ON l.id=d.ledger_entry_id AND l.kind='grant' AND l.ref_type='redeem'
 JOIN wallets w ON w.id=l.wallet_id AND w.user_id=d.user_id
 WHERE d.user_id=$1 AND l.amount_nano>0 AND d.created_at>=$2 AND d.created_at<=$3`, user, c.rechargeStart(), now).Scan(&n)
	return money.Amount(n), err
}

// Each group of qualifying payments earns one grant. Never count wallet adjustments,
// campaign gifts or affiliate payments as recharges. First-ever tests include linked workspaces.
func (c *Campaign) earned(ctx context.Context, q db.Querier, user uuid.UUID, now time.Time) (int, error) {
	t := c.Trigger
	if t == nil {
		return c.PerUserLimit, nil
	}
	if t.Kind == "newDiscount" || c.StartsAt == nil || now.Before(*c.StartsAt) {
		return 0, nil
	}
	for _, r := range c.rewardItems() {
		if r.Type == "restore" || r.Type == "extend" {
			ok, err := subscription.ActivityReady(ctx, q, user, r.PlanIDs[0], now, r.Kind)
			if err != nil || !ok {
				return 0, err
			}
		}
	}
	if t.Exclusive != "" {
		rows, err := q.Query(ctx, `SELECT c.conditions FROM benefit_claims b JOIN benefit_campaigns c ON c.id=b.campaign_id WHERE b.user_id IN `+identity.WorkspaceIDs("$1")+` AND b.campaign_id<>$2`, user, c.ID)
		if err != nil {
			return 0, err
		}
		defer rows.Close()
		for rows.Next() {
			var raw string
			var other activityConditions
			if err = rows.Scan(&raw); err != nil {
				return 0, err
			}
			if err = json.Unmarshal([]byte(raw), &other); err != nil {
				return 0, err
			}
			if other.Trigger != nil && other.Trigger.Exclusive == t.Exclusive {
				return 0, nil
			}
		}
		if err = rows.Err(); err != nil {
			return 0, err
		}
		rows.Close()
	}
	if t.Kind == "totalRecharge" {
		if c.EndsAt != nil && !now.Before(*c.EndsAt) {
			return 0, nil
		}
		sum, err := c.rechargeTotal(ctx, q, user, now)
		if err != nil {
			return 0, err
		}
		threshold, err := money.Parse(t.Amount)
		if err != nil || threshold <= 0 {
			return 0, err
		}
		return int(min(sum/threshold, money.Amount(c.PerUserLimit))), nil
	}
	matches := func(pid uuid.UUID) bool { return len(t.PlanIDs) == 0 || slices.Contains(t.PlanIDs, pid) }
	if t.Kind == "paidActive" {
		// Renewals keep the original grant source. Require payment for this
		// exact subscription and plan, regardless of how it was first opened.
		rows, err := q.Query(ctx, `SELECT s.plan_id FROM subscriptions s
			WHERE s.user_id=$1 AND s.status='active' AND s.starts_at<=$2 AND s.ends_at>$2
			AND s.benefit_group_id IS NULL AND EXISTS (
				SELECT 1 FROM plan_purchases p WHERE p.user_id=s.user_id
				AND p.subscription_id=s.id AND p.plan_id=s.plan_id AND p.price_nano>0
			)`, user, now)
		if err != nil {
			return 0, err
		}
		defer rows.Close()
		for rows.Next() {
			var pid uuid.UUID
			if err = rows.Scan(&pid); err != nil {
				return 0, err
			}
			if matches(pid) {
				return 1, nil
			}
		}
		return 0, rows.Err()
	}
	if t.Kind == "active" || t.Kind == "continuous" {
		rows, err := q.Query(ctx, `SELECT plan_id, starts_at, ends_at FROM subscriptions WHERE user_id=$1 AND status='active' AND starts_at<=$2 AND ends_at>$2`, user, now)
		if err != nil {
			return 0, err
		}
		defer rows.Close()
		for rows.Next() {
			var pid uuid.UUID
			var start, end time.Time
			if err = rows.Scan(&pid, &start, &end); err != nil {
				return 0, err
			}
			if matches(pid) && ((t.Kind == "active" && !start.After(*c.StartsAt)) || (t.Kind == "continuous" && !start.AddDate(0, 0, t.Count).After(now))) {
				return 1, nil
			}
		}
		return 0, rows.Err()
	}
	first := strings.HasPrefix(t.Kind, "first")
	var query string
	if t.recharge() {
		query = `SELECT d.user_id,d.created_at,l.amount_nano FROM redemptions d
 JOIN redeem_batches b ON b.id=d.batch_id AND b.kind='wallet_credit'
 JOIN ledger_entries l ON l.id=d.ledger_entry_id AND l.kind='grant' AND l.ref_type='redeem'
 JOIN wallets w ON w.id=l.wallet_id AND w.user_id=d.user_id
 WHERE l.amount_nano>0 AND d.user_id IN ` + identity.WorkspaceIDs("$1") + ` ORDER BY d.created_at,d.id`
	} else {
		query = `SELECT user_id,created_at,plan_id,action FROM plan_purchases WHERE price_nano>0 AND user_id IN ` + identity.WorkspaceIDs("$1") + ` ORDER BY created_at,id`
	}
	rows, err := q.Query(ctx, query, user)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	var count int

	minAmount, _ := money.Parse(t.Amount)
	for rows.Next() {
		var id, pid uuid.UUID
		var at time.Time
		var amount money.Amount
		var action string
		if t.recharge() {
			var n int64
			err = rows.Scan(&id, &at, &n)
			amount = money.Amount(n)
		} else {
			err = rows.Scan(&id, &at, &pid, &action)
		}
		if err != nil {
			return 0, err
		}
		if id == user && !at.Before(*c.StartsAt) && !at.After(now) && (c.EndsAt == nil || at.Before(*c.EndsAt)) {
			if t.recharge() {
				if amount >= minAmount {
					count++
				}
			} else if matches(pid) && (t.Kind == "purchase" || first || action == t.Kind) {
				count++
			}
		}
		if first {
			break
		}
	}
	if err = rows.Err(); err != nil {
		return 0, err
	}

	if !t.recharge() {
		count /= max(1, t.Count)
	}
	return min(count, c.PerUserLimit), nil
}

// The preview is advisory. Every grant rechecks the rule, identity, stock and
// audience in claimCampaign's transaction, including when two Masters race.
func (s *Service) activityRecipients(ctx context.Context, c *Campaign) ([]sparkRecipient, int, error) {
	now := s.now()
	if now.Before(*c.StartsAt) {
		now = *c.StartsAt
	}
	// Only evaluate users with a relevant payment or live subscription.
	candidates := `SELECT DISTINCT user_id FROM plan_purchases WHERE price_nano>0 AND created_at>=$1 AND created_at<=$2`
	since := *c.StartsAt
	if c.Trigger.recharge() {
		since = c.rechargeStart()
		candidates = `SELECT DISTINCT user_id FROM redemptions WHERE ledger_entry_id IS NOT NULL AND created_at>=$1 AND created_at<=$2`
	}
	if c.Trigger.Kind == "continuous" || c.Trigger.Kind == "active" || c.Trigger.Kind == "paidActive" {
		if c.Trigger.Kind == "paidActive" {
			since = now
		}
		candidates = `SELECT DISTINCT user_id FROM subscriptions WHERE status='active' AND starts_at<=$1 AND ends_at>$2`
		if c.Trigger.Kind == "continuous" {
			since = now.AddDate(0, 0, -c.Trigger.Count)
		}
	}
	ids, err := s.pool.Query(ctx, candidates+" ORDER BY user_id", since, now)
	if err != nil {
		return nil, 0, err
	}
	var eligible []uuid.UUID
	for ids.Next() {
		var id uuid.UUID
		if err = ids.Scan(&id); err != nil {
			ids.Close()
			return nil, 0, err
		}
		eligible = append(eligible, id)
	}
	ids.Close()
	if err = ids.Err(); err != nil || len(eligible) == 0 {
		return nil, 0, err
	}
	var users []subscription.AudienceUser
	for batch := range slices.Chunk(eligible, 500) {
		part, _, e := subscription.AudienceUsers(ctx, s.pool, c.Conditions, now, batch)
		if e != nil {
			return nil, 0, e
		}
		users = append(users, part...)
	}
	rows, err := s.pool.Query(ctx, `SELECT w.id,w.person_id,count(b.id) FROM workspace_directory w
 LEFT JOIN benefit_claims b ON b.user_id=w.id AND b.campaign_id=$1 GROUP BY w.id,w.person_id`, c.ID)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	people := map[uuid.UUID]uuid.UUID{}
	counts := map[uuid.UUID]int{}
	for rows.Next() {
		var id, person uuid.UUID
		var n int
		if err = rows.Scan(&id, &person, &n); err != nil {
			return nil, 0, err
		}
		people[id] = person
		counts[person] += n
	}
	if err = rows.Err(); err != nil {
		return nil, 0, err
	}
	rows.Close()
	result := []sparkRecipient{}
	seen := map[uuid.UUID]bool{}
	for _, u := range users {
		person, ok := people[u.ID]
		if !ok || seen[person] || counts[person] >= c.PerUserLimit {
			continue
		}
		n, e := c.earned(ctx, s.pool, u.ID, now)
		if e != nil {
			return nil, 0, e
		}
		if n <= counts[person] {
			continue
		}
		seen[person] = true
		if len(result) < sparkBatchSize {
			result = append(result, sparkRecipient{AudienceUser: u, Pending: n - counts[person]})
		}
	}
	return result, len(seen), nil
}

// Run off the payment path. Committed orders survive restarts and retries.
func (s *Service) RefreshActivities(ctx context.Context) error {
	rows, err := s.pool.Query(ctx, `SELECT `+campaignCols+` FROM benefit_campaigns WHERE status='active' AND stock<>0 AND conditions LIKE '%"trigger":%' AND starts_at<=$1 AND (ends_at IS NULL OR ends_at>$1) ORDER BY created_at,id`, s.now())
	if err != nil {
		return err
	}
	defer rows.Close()
	var campaigns []*Campaign
	for rows.Next() {
		c, e := scanCampaign(rows)
		if e != nil {
			return e
		}
		if c.Trigger != nil && c.Trigger.Auto {
			campaigns = append(campaigns, c)
		}
	}
	if err = rows.Err(); err != nil {
		return err
	}
	rows.Close()
	for _, c := range campaigns {
		users, _, e := s.activityRecipients(ctx, c)
		if e != nil {
			s.log.ErrorContext(ctx, "activity preview", "campaign", c.ID, "err", e)
			continue
		}
		for _, u := range users {
			if ctx.Err() != nil {
				return ctx.Err()
			}
			_, e = s.claimCampaign(ctx, Actor{ID: u.ID, Name: u.Name}, u.ID, c.ID, uuid.New(), 0, RequestMeta{}, "activity.auto", c.Version)
			if e != nil {
				s.log.WarnContext(ctx, "activity grant pending", "campaign", c.ID, "user", u.ID, "err", e)
				if apperr.As(e).Code == apperr.VersionConflict().Code {
					break
				}
				continue
			}
			if c.Stock > 0 {
				c.Version++
				c.Stock--
				if c.Stock == 0 {
					break
				}
			}
		}
	}
	return nil
}
