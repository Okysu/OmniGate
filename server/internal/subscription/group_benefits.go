package subscription

import (
	"context"
	"encoding/json"
	"time"

	"github.com/google/uuid"
	"omnigate/internal/apperr"
	"omnigate/internal/platform/db"
)

const groupPause = "用户组福利资格暂停"

// Called in the same transaction as a membership change. Keeping the subscription ID
// lets session windows survive both rejoining the group and a new monthly allowance.
func SyncMemberBenefits(ctx context.Context, tx db.Tx, uid, gid uuid.UUID, now time.Time) error {
	if err := LockUser(ctx, tx, uid); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `UPDATE subscriptions SET status='cancelled',cancelled_at=$3,cancel_note=$4,version=version+1,updated_at=$3
 WHERE user_id=$1 AND benefit_group_id IS NOT NULL AND status='active' AND benefit_group_id<>$2`, uid, gid, now, groupPause)
	if err != nil {
		return err
	}
	rows, err := tx.Query(ctx, `SELECT gp.plan_id FROM group_plans gp JOIN plans p ON p.id=gp.plan_id WHERE gp.group_id=$1 AND p.status='active' ORDER BY gp.plan_id`, gid)
	if err != nil {
		return err
	}
	ids, err := db.CollectRows[uuid.UUID](rows)
	if err != nil {
		return err
	}
	for _, id := range ids {
		if err := syncBenefit(ctx, tx, uid, gid, id, now); err != nil {
			return err
		}
	}
	return nil
}

func syncBenefit(ctx context.Context, tx db.Tx, uid, gid, pid uuid.UUID, now time.Time) error {
	var id uuid.UUID
	var end time.Time
	var status string
	var manual bool
	err := tx.QueryRow(ctx, `SELECT id,ends_at,status,cancelled_by IS NOT NULL FROM subscriptions WHERE user_id=$1 AND benefit_group_id=$2 AND plan_id=$3 FOR UPDATE`, uid, gid, pid).Scan(&id, &end, &status, &manual)
	fresh := db.IsNoRows(err)
	if !fresh && err != nil {
		return err
	}
	if !fresh {
		if status == StatusCancelled && manual {
			return nil
		}
		if end.After(now) {
			if status == StatusActive {
				return nil
			}
			_, err = tx.Exec(ctx, `UPDATE subscriptions SET status='active',cancelled_at=NULL,cancel_note=NULL,version=version+1,updated_at=$2 WHERE id=$1`, id, now)
			return err
		}
	}
	plan, err := PlanTx(ctx, tx, pid, now, false)
	if err != nil {
		return err
	}
	if plan.Status != PlanActive {
		return nil
	}
	period, err := plan.Period()
	if err != nil {
		return err
	}
	models, err := json.Marshal(plan.Models)
	if err != nil {
		return err
	}
	rules, err := json.Marshal(plan.Rules)
	if err != nil {
		return err
	}
	if fresh {
		id, err = uuid.NewV7()
		if err != nil {
			return err
		}
		_, err = tx.Exec(ctx, `INSERT INTO subscriptions(id,user_id,benefit_group_id,plan_id,plan_name,models,rules,starts_at,ends_at,source,created_at,updated_at)
  VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,'admin',$8,$8)`, id, uid, gid, pid, plan.Name, models, rules, now, now.Add(period))
	} else {
		if _, err := tx.Exec(ctx, `INSERT INTO group_subscription_cycles(subscription_id,starts_at,ends_at,rules) SELECT id,starts_at,ends_at,rules FROM subscriptions WHERE id=$1`, id); err != nil {
			return err
		}
		start := end.Add(now.Sub(end) / period * period)
		_, err = tx.Exec(ctx, `UPDATE subscriptions SET status='active',cancelled_at=NULL,cancel_note=NULL,plan_name=$2,models=$3,rules=$4,starts_at=$5,ends_at=$6,version=version+1,updated_at=$7 WHERE id=$1`, id, plan.Name, models, rules, start, start.Add(period), now)
	}
	return err
}

type BenefitImpact struct {
	Members  int `json:"members"`
	Adopted  int `json:"adopted"`
	Created  int `json:"created"`
	Restored int `json:"restored"`
}

// ConfigureGroupPlan previews and applies the same selection. Adoption is opt-in and
// confined to unambiguously free manual grants of the exact hidden plan.
func ConfigureGroupPlan(ctx context.Context, tx db.Tx, gid, pid uuid.UUID, enable, adopt, preview bool, now time.Time) (BenefitImpact, error) {
	var out BenefitImpact
	plan, err := PlanTx(ctx, tx, pid, now, false)
	if err != nil {
		return out, err
	}
	if enable && plan.Status != PlanActive {
		return out, PlanArchivedError()
	}
	if adopt && (!plan.Hidden || (plan.ListPrice != nil && *plan.ListPrice != 0)) {
		return out, apperr.Validation("仅可接管不公开销售的免费套餐", nil)
	}
	rows, err := tx.Query(ctx, `SELECT id FROM users WHERE group_id=$1 ORDER BY id`, gid)
	if err != nil {
		return out, err
	}
	members, err := db.CollectRows[uuid.UUID](rows)
	if err != nil {
		return out, err
	}
	// Serialize by user before locking their rows, as ordinary grants do.
	eligible := members[:0]
	for _, uid := range members {
		if err := LockUser(ctx, tx, uid); err != nil {
			return out, err
		}
		var current uuid.UUID
		if err := tx.QueryRow(ctx, `SELECT group_id FROM users WHERE id=$1 FOR UPDATE`, uid).Scan(&current); err != nil {
			return out, err
		}
		if current == gid {
			eligible = append(eligible, uid)
		}
	}
	members = eligible
	out.Members = len(members)
	if !enable {
		if preview {
			return out, nil
		}
		if _, err = tx.Exec(ctx, `DELETE FROM group_plans WHERE group_id=$1 AND plan_id=$2`, gid, pid); err != nil {
			return out, err
		}
		_, err = tx.Exec(ctx, `UPDATE subscriptions SET status='cancelled',cancelled_at=$3,cancel_note=$4,updated_at=$3,version=version+1 WHERE benefit_group_id=$1 AND plan_id=$2 AND status='active'`, gid, pid, now, groupPause)
		return out, err
	}
	if !preview {
		if _, err = tx.Exec(ctx, `INSERT INTO group_plans(group_id,plan_id) VALUES ($1,$2) ON CONFLICT DO NOTHING`, gid, pid); err != nil {
			return out, err
		}
	}
	for _, uid := range members {
		var linked bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM subscriptions WHERE user_id=$1 AND benefit_group_id=$2 AND plan_id=$3)`, uid, gid, pid).Scan(&linked); err != nil {
			return out, err
		}
		if linked {
			out.Restored++
		} else {
			var candidates []uuid.UUID
			if adopt {
				r, err := tx.Query(ctx, `SELECT s.id FROM subscriptions s WHERE s.user_id=$1 AND s.plan_id=$2 AND s.status='active' AND s.starts_at<=$3 AND s.ends_at>$3 AND s.source='admin' AND s.benefit_group_id IS NULL AND EXISTS(SELECT 1 FROM users a WHERE CAST(a.id AS text)=s.source_ref) AND NOT EXISTS(SELECT 1 FROM plan_purchases p WHERE p.subscription_id=s.id) AND NOT EXISTS(SELECT 1 FROM redemptions d WHERE d.subscription_id=s.id) FOR UPDATE OF s`, uid, pid, now)
				if err != nil {
					return out, err
				}
				candidates, err = db.CollectRows[uuid.UUID](r)
				if err != nil {
					return out, err
				}
			}
			if len(candidates) > 1 {
				return out, apperr.Validation("有成员同时持有多份相同赠送订阅，请先核对", nil)
			}
			if len(candidates) == 1 {
				out.Adopted++
				if !preview {
					if _, err := tx.Exec(ctx, `UPDATE subscriptions SET benefit_group_id=$2,version=version+1 WHERE id=$1`, candidates[0], gid); err != nil {
						return out, err
					}
				}
			} else {
				out.Created++
			}
		}
		if !preview {
			if err := syncBenefit(ctx, tx, uid, gid, pid, now); err != nil {
				return out, err
			}
		}
	}
	return out, nil
}
