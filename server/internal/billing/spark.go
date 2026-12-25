package billing

import (
	"context"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"
	"omnigate/internal/apperr"
	"omnigate/internal/platform/db"
	"omnigate/internal/platform/httpx"
	"omnigate/internal/subscription"
)

// Only a posted direct rebate triggers a check. No walk up the referral tree,
// and no calls back into Redeem: campaign credits cannot trigger more rebates.
// Any missed grants can be claimed normally or retried from the admin preview.
func (s *Service) awardSpark(ctx context.Context, trigger Actor, inviter uuid.UUID, meta RequestMeta) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	tiers, err := s.pendingSpark(ctx, inviter)
	if err != nil {
		s.log.ErrorContext(ctx, "load spark milestones", "user", inviter, "err", err)
		return
	}
	for _, c := range tiers {
		_, err = s.claimCampaign(ctx, trigger, inviter, c.ID, uuid.New(), 0, meta, "spark.auto", c.Version)
		if err != nil {
			switch apperr.As(err).Code {
			case "campaign_not_eligible", "campaign_limit", "campaign_unavailable", "campaign_sold_out":
				continue
			}
			s.log.WarnContext(ctx, "spark grant pending", "user", inviter, "campaign", c.ID, "err", err)
		}
	}
}

func (s *Service) pendingSpark(ctx context.Context, inviter uuid.UUID) ([]*Campaign, error) {
	rows, err := s.pool.Query(ctx, `SELECT `+campaignCols+` FROM benefit_campaigns c
 WHERE status='active' AND stock<>0 AND conditions LIKE '%"minPaidInvitees"%'
 AND (starts_at IS NULL OR starts_at<=$1) AND (ends_at IS NULL OR ends_at>$1)
 AND NOT EXISTS (SELECT 1 FROM benefit_claims bc WHERE bc.campaign_id=c.id AND bc.user_id=$2)
 ORDER BY created_at,id`, s.now(), inviter)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var tiers []*Campaign
	for rows.Next() {
		c, err := scanCampaign(rows)
		if err != nil {
			return nil, err
		}
		if c.Conditions.MinPaidInvitees > 0 {
			tiers = append(tiers, c)
		}
	}
	return tiers, rows.Err()
}

type sparkRecipient struct {
	subscription.AudienceUser
	PaidInvitees int `json:"paidInvitees"`
	Pending      int `json:"pending,omitempty"`
}

const sparkBatchSize = 50

// Preview uses exactly the same audience filters as claiming. A person with
// several qualifying workspaces receives one grant in the first eligible one.
func (s *Service) sparkRecipients(ctx context.Context, c *Campaign) ([]sparkRecipient, int, error) {
	users, _, err := subscription.AudienceUsers(ctx, s.pool, c.Conditions, s.now(), nil)
	if err != nil {
		return nil, 0, err
	}
	byID := make(map[uuid.UUID]subscription.AudienceUser, len(users))
	for _, u := range users {
		byID[u.ID] = u
	}
	rows, err := s.pool.Query(ctx, `SELECT u.id,w.person_id,`+subscription.PaidInviteesSQL+`
 FROM users u JOIN workspace_directory w ON u.id=w.id
 WHERE EXISTS (SELECT 1 FROM referral_rebates rb WHERE rb.inviter_id=u.id)
 AND NOT EXISTS (SELECT 1 FROM benefit_claims bc JOIN workspace_directory p ON p.id=bc.user_id
 WHERE bc.campaign_id=$1 AND p.person_id=w.person_id) ORDER BY u.id`, c.ID)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	seen := map[uuid.UUID]bool{}
	out := []sparkRecipient{}
	for rows.Next() {
		var id, person uuid.UUID
		var count int
		if err := rows.Scan(&id, &person, &count); err != nil {
			return nil, 0, err
		}
		user, ok := byID[id]
		if !ok || seen[person] || count < c.Conditions.MinPaidInvitees {
			continue
		}
		seen[person] = true
		if len(out) < sparkBatchSize {
			out = append(out, sparkRecipient{AudienceUser: user, PaidInvitees: count})
		}
	}
	return out, len(seen), rows.Err()
}

func (h *Handler) sparkTier(r *http.Request) (*Campaign, error) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		return nil, apperr.NotFound("星火计划档位")
	}
	c, err := scanCampaign(h.svc.pool.QueryRow(r.Context(), `SELECT `+campaignCols+` FROM benefit_campaigns WHERE id=$1`, id))
	if db.IsNoRows(err) {
		return nil, apperr.NotFound("星火计划档位")
	}
	if err != nil {
		return nil, err
	}
	if c.Conditions.MinPaidInvitees <= 0 && c.Trigger == nil {
		return nil, apperr.Validation("请选择星火计划档位", nil)
	}
	return c, nil
}

func (h *Handler) sparkPreview(w http.ResponseWriter, r *http.Request) {
	c, err := h.sparkTier(r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	var items []sparkRecipient
	var total int
	if c.Trigger != nil {
		items, total, err = h.svc.activityRecipients(r.Context(), c)
	} else {
		items, total, err = h.svc.sparkRecipients(r.Context(), c)
	}
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	now := h.svc.now()
	stock := c.Stock
	for _, reward := range c.rewardItems() {
		if reward.Type != "subscription" {
			continue
		}
		p, err := subscription.PlanTx(r.Context(), h.svc.pool, *reward.PlanID, now, false)
		if err != nil {
			httpx.WriteError(w, r, err)
			return
		}
		if p.Status != subscription.PlanActive || !p.Stackable || !p.Hidden {
			stock = 0
		} else if p.Stock >= 0 && (stock < 0 || p.Stock < stock) {
			stock = p.Stock
		}
	}
	available := c.Status == "active" && stock != 0 && (c.StartsAt == nil || !now.Before(*c.StartsAt)) && (c.EndsAt == nil || now.Before(*c.EndsAt))
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"version": c.Version, "items": items, "total": total, "stock": stock, "available": available})
}

func (h *Handler) sparkBackfill(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Version int         `json:"version"`
		UserIDs []uuid.UUID `json:"userIds"`
	}
	if err := httpx.DecodeJSON(r, &body); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	c, err := h.sparkTier(r)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	if c.Version != body.Version {
		httpx.WriteError(w, r, apperr.VersionConflict())
		return
	}
	if len(body.UserIDs) == 0 || len(body.UserIDs) > sparkBatchSize {
		httpx.WriteError(w, r, apperr.Validation("每批请选择 1 至 50 位用户", nil))
		return
	}
	granted := []uuid.UUID{}
	failed := map[uuid.UUID]string{}
	seen := map[uuid.UUID]bool{}
	for _, uid := range body.UserIDs {
		if seen[uid] {
			continue
		}
		seen[uid] = true
		source := "spark.backfill"
		if c.Trigger != nil {
			source = "activity.backfill"
		}
		_, err := h.svc.claimCampaign(r.Context(), actor(r), uid, c.ID, uuid.New(), 0, meta(r), source, c.Version)
		if err != nil {
			failed[uid] = apperr.As(err).Message
			if apperr.As(err).Kind == apperr.KindInternal {
				h.svc.log.ErrorContext(r.Context(), "spark backfill failed", "user", uid, "campaign", c.ID, "err", err)
			}
			continue
		}
		granted = append(granted, uid)
		// Finite stock increments the version once on every successful claim.
		if c.Stock > 0 {
			c.Version++
		}
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"granted": granted, "failed": failed})
}
