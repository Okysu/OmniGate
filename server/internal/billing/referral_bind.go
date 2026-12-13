package billing

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"omnigate/internal/apperr"
	"omnigate/internal/money"
	"omnigate/internal/platform/db"
	"omnigate/internal/platform/httpx"
)

const ActionReferralBind = "referral.bind"

// Serialize graph changes, including sign-up, so simultaneous inverse bindings
// cannot both pass the cycle check. Redemption does not acquire this lock.
func lockReferralGraph(ctx context.Context, tx db.Tx) error {
	if tx.Dialect() == db.SQLite {
		return nil // BEGIN IMMEDIATE
	}
	_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(1380271698, 1)`)
	return err
}

// Walk the inviter's ancestors by person, not workspace. UNION stops even if
// linking identities has since collapsed a pre-existing chain into a cycle.
func referralCycle(ctx context.Context, tx db.Tx, inviter, invitee uuid.UUID) (bool, error) {
	var cycle bool
	err := tx.QueryRow(ctx, `WITH RECURSIVE ancestors(person) AS (
		SELECT person_id FROM workspace_directory WHERE id=$1
		UNION
		SELECT parent.person_id FROM ancestors a
		JOIN workspace_directory child ON child.person_id=a.person
		JOIN referrals r ON r.invitee_id=child.id
		JOIN workspace_directory parent ON parent.id=r.inviter_id
	) SELECT EXISTS(SELECT 1 FROM ancestors WHERE person=(SELECT person_id FROM workspace_directory WHERE id=$2))`,
		inviter, invitee).Scan(&cycle)
	return cycle, err
}

type bindReferralInput struct {
	InviterID  uuid.UUID `json:"inviterId"`
	InviteeID  uuid.UUID `json:"inviteeId"`
	Backfill   bool      `json:"backfill"`
	Note       string    `json:"note"`
	PreviewKey string    `json:"previewKey"`
}

type missedRebate struct {
	RedemptionID   uuid.UUID `json:"redemptionId"`
	RechargedAt    time.Time `json:"rechargedAt"`
	Recharge       string    `json:"recharge"`
	Rebate         string    `json:"rebate"`
	amount, credit money.Amount
}

type referralBinding struct {
	InviterID    uuid.UUID      `json:"inviterId"`
	InviterName  string         `json:"inviterName"`
	InviteeID    uuid.UUID      `json:"inviteeId"`
	InviteeName  string         `json:"inviteeName"`
	AlreadyBound bool           `json:"alreadyBound"`
	Backfill     bool           `json:"backfill"`
	Enabled      bool           `json:"enabled"`
	Rate         string         `json:"rate"`
	MinRecharge  string         `json:"minRecharge"`
	AlreadyPaid  int            `json:"alreadyPaid"`
	Ineligible   int            `json:"ineligible"`
	Items        []missedRebate `json:"items"`
	Total        string         `json:"total"`
	PreviewKey   string         `json:"previewKey"`
}

func (h *Handler) bindReferral(w http.ResponseWriter, r *http.Request) {
	var in bindReferralInput
	if err := httpx.DecodeJSON(r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	dry := r.URL.Query().Get("dryRun")
	if dry != "" && dry != "true" && dry != "false" {
		httpx.WriteError(w, r, apperr.Validation("dryRun 必须为 true 或 false", nil))
		return
	}
	res, err := h.svc.adminBindReferral(r.Context(), actor(r), in, dry == "true", meta(r))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, res)
}

// Read the actual credited ledger amounts. Plan codes, manual credits,
// campaign rewards and rebate entries are never eligible recharges.
func (b *referralBinding) loadRecharges(ctx context.Context, tx db.Tx, cfg ReferralConfig) error {
	rows, err := tx.Query(ctx, `SELECT d.id, d.created_at, l.amount_nano, rb.id IS NOT NULL
		FROM redemptions d
		JOIN redeem_batches batch ON batch.id=d.batch_id AND batch.kind='wallet_credit'
		JOIN ledger_entries l ON l.id=d.ledger_entry_id AND l.kind='grant' AND l.ref_type='redeem'
		JOIN wallets w ON w.id=l.wallet_id AND w.user_id=d.user_id
		LEFT JOIN referral_rebates rb ON rb.redemption_id=d.id
		WHERE d.user_id=$1 ORDER BY d.created_at,d.id`, b.InviteeID)
	if err != nil {
		return err
	}
	defer rows.Close()
	var total money.Amount
	for rows.Next() {
		var item missedRebate
		var nano int64
		var paid bool
		if err := rows.Scan(&item.RedemptionID, &item.RechargedAt, &nano, &paid); err != nil {
			return err
		}
		if paid {
			b.AlreadyPaid++
			continue
		}
		item.amount = money.Amount(nano)
		item.credit = cfg.rebate(item.amount)
		if item.credit <= 0 {
			b.Ineligible++
			continue
		}
		total, err = total.Add(item.credit)
		if err != nil {
			return apperr.Validation("补发总额超出可表示范围", nil)
		}
		item.RechargedAt = item.RechargedAt.UTC()
		item.Recharge, item.Rebate = item.amount.String(), item.credit.String()
		b.Items = append(b.Items, item)
	}
	b.Total = total.String()
	return rows.Err()
}

func (s *Service) adminBindReferral(ctx context.Context, admin Actor, in bindReferralInput, dry bool, meta RequestMeta) (*referralBinding, error) {
	in.Note = strings.TrimSpace(in.Note)
	if in.InviterID == uuid.Nil || in.InviteeID == uuid.Nil || in.InviterID == in.InviteeID {
		return nil, apperr.Validation("请选择不同的邀请人和受邀人", nil)
	}
	if utf8.RuneCountInString(in.Note) > 200 {
		return nil, apperr.Validation("备注最多 200 字", nil)
	}
	if !dry && in.PreviewKey == "" {
		return nil, apperr.Validation("请先预览邀请关系和补发明细", nil)
	}
	cfg := s.referralConfig(ctx)
	if in.Backfill && (!cfg.Enabled || cfg.RateBP <= 0) {
		return nil, apperr.Validation("邀请返利未开启或比例为零，可先仅补绑定", nil)
	}
	var res *referralBinding
	var credited *walletRow
	err := db.InTx(ctx, s.pool, func(tx db.Tx) error {
		credited = nil
		if !dry {
			if err := lockReferralGraph(ctx, tx); err != nil {
				return err
			}
		}
		res = &referralBinding{InviterID: in.InviterID, InviteeID: in.InviteeID, Backfill: in.Backfill,
			Enabled: cfg.Enabled, Rate: cfg.Rate, MinRecharge: cfg.MinRecharge.String(), Total: "0", Items: []missedRebate{}}
		var bound *uuid.UUID
		err := tx.QueryRow(ctx, `SELECT a.display_name,b.display_name,r.inviter_id
			FROM users a CROSS JOIN users b LEFT JOIN referrals r ON r.invitee_id=b.id
			WHERE a.id=$1 AND b.id=$2`, in.InviterID, in.InviteeID).Scan(&res.InviterName, &res.InviteeName, &bound)
		if db.IsNoRows(err) {
			return apperr.NotFound("邀请人或受邀人")
		}
		if err != nil {
			return err
		}
		if bound != nil && *bound != in.InviterID {
			return apperr.New(apperr.KindConflict, "referral_already_bound", "受邀人已有其他邀请人，不能覆盖")
		}
		res.AlreadyBound = bound != nil
		cycle, err := referralCycle(ctx, tx, in.InviterID, in.InviteeID)
		if err != nil {
			return err
		}
		if cycle {
			return apperr.New(apperr.KindConflict, "referral_cycle", "不能邀请自己的工作区或形成循环邀请")
		}
		if in.Backfill {
			if !dry {
				// Redeem locks this same wallet before checking the invitation.
				// A concurrent recharge therefore either changes this preview
				// or sees the new binding after commit.
				if _, err := s.lockWallet(ctx, tx, in.InviteeID, true); err != nil {
					return err
				}
			}
			if err := res.loadRecharges(ctx, tx, cfg); err != nil {
				return err
			}
		}
		data, err := json.Marshal(res)
		if err != nil {
			return err
		}
		res.PreviewKey = fmt.Sprintf("%x", sha256.Sum256(data))
		if dry {
			return nil
		}
		if res.PreviewKey != in.PreviewKey {
			return apperr.New(apperr.KindConflict, "referral_preview_changed", "邀请关系、充值记录或返利规则已变化，请重新预览")
		}
		if !res.AlreadyBound {
			if _, err := tx.Exec(ctx, `INSERT INTO referrals(invitee_id,inviter_id,created_at) VALUES ($1,$2,$3)`,
				in.InviteeID, in.InviterID, s.now()); err != nil {
				return err
			}
		} else if len(res.Items) == 0 {
			return nil
		}
		if len(res.Items) > 0 {
			credited, err = s.lockWallet(ctx, tx, in.InviterID, true)
			if err != nil {
				return err
			}
			invitee := Actor{ID: in.InviteeID, Name: res.InviteeName}
			for _, item := range res.Items {
				if err := s.postReferral(ctx, tx, credited, invitee, item.RedemptionID, item.amount, item.credit, cfg.Rate, &admin.ID); err != nil {
					return err
				}
			}
		}
		return s.audit(ctx, tx, admin, meta, ActionReferralBind, "user", in.InviteeID.String(), map[string]any{
			"inviterId": in.InviterID, "inviteeId": in.InviteeID, "newBinding": !res.AlreadyBound,
			"backfill": in.Backfill, "rate": cfg.Rate, "minRecharge": res.MinRecharge, "count": len(res.Items),
			"total": res.Total, "note": in.Note, "previewKey": res.PreviewKey,
		})
	})
	if err != nil {
		return nil, err
	}
	if credited != nil {
		s.dispatch(ctx, credited)
		s.awardSpark(ctx, admin, in.InviterID, meta)
	}
	return res, nil
}
