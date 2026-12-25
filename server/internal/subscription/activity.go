package subscription

import (
	"context"
	"time"

	"github.com/google/uuid"
	"omnigate/internal/apperr"
	"omnigate/internal/platform/db"
)

const activityTarget = "SELECT " + subCols + subFrom + ` WHERE s.user_id=$1 AND s.plan_id=$2 AND s.status='active' AND s.starts_at<=$3 AND s.ends_at>$3 AND s.benefit_group_id IS NULL ORDER BY s.ends_at,s.id LIMIT 1`

// ActivityReady excludes missing targets and full windows from previews.
func ActivityReady(ctx context.Context, q db.Querier, user, plan uuid.UUID, now time.Time, rule string) (bool, error) {
	sub, err := scanSub(q.QueryRow(ctx, activityTarget, user, plan, now))
	if db.IsNoRows(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if rule == "" {
		return true, nil
	}
	view, err := DescribeTx(ctx, q, sub, now)
	if err != nil {
		return false, err
	}
	for _, r := range view.Rules {
		if r.ID == rule && r.Meter == MeterCharge && r.Window.Kind != WindowLifetime {
			return r.Used != "0", nil
		}
	}
	return false, nil
}

// ApplyActivityTx operates under the campaign claim's user lock. One named
// subscription receives the reward, even when the plan is stackable.
func ApplyActivityTx(ctx context.Context, tx db.Tx, user, plan uuid.UUID, now time.Time, kind, ruleID string, quantity int) (uuid.UUID, error) {
	if quantity < 1 || quantity > 100 {
		return uuid.Nil, apperr.Validation("奖励数量无效", nil)
	}
	now = dbTime(now)
	sub, err := scanSub(tx.QueryRow(ctx, activityTarget+" FOR UPDATE OF s", user, plan, now))
	if db.IsNoRows(err) {
		return uuid.Nil, apperr.Validation("需要持有指定的有效非分组福利订阅", nil)
	}
	if err != nil {
		return uuid.Nil, err
	}
	if kind == "extend" {
		_, err = tx.Exec(ctx, `UPDATE subscriptions SET ends_at=$2,version=version+1,updated_at=$3 WHERE id=$1`, sub.ID, sub.EndsAt.AddDate(0, 0, quantity), now)
		return sub.ID, err
	}
	if kind != "restore" {
		return uuid.Nil, apperr.Validation("奖励类型无效", nil)
	}
	compiled, err := compileRules(sub.Rules)
	if err != nil {
		return uuid.Nil, err
	}
	for _, r := range compiled {
		if r.ID != ruleID || r.Meter != MeterCharge || r.Window.Kind == WindowLifetime {
			continue
		}
		usage, e := loadUsage(ctx, tx, []usageQuery{{sub.ID, r.ID, r.usageSince(sub.StartsAt, now)}})
		if e != nil {
			return uuid.Nil, e
		}
		rows := usage[usageKey{sub.ID, r.ID}]
		st := r.state(sub.StartsAt, now, rows)
		if st.used.Sign() == 0 {
			return uuid.Nil, apperr.Validation("该窗口已满额，产生用量后再领取", nil)
		}
		want := maxDec(Dec{}, st.used.Sub(r.limit.Mul(DecNano(int64(quantity)*10000000))))

		if err = setWindowUsed(ctx, tx, sub, r, rows, want, now); err != nil {
			return uuid.Nil, err
		}
		return sub.ID, saveQuotaRules(ctx, tx, sub, now)
	}
	return uuid.Nil, apperr.Validation("该订阅没有指定的可恢复金额窗口", nil)
}
