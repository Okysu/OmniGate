package billing

import (
	"context"
	"net/http"
	"time"

	"github.com/google/uuid"

	"omnigate/internal/auth"
	"omnigate/internal/platform/httpx"
	"omnigate/internal/pricing"
	"omnigate/internal/subscription"
	"omnigate/internal/usergroup"
)

// UseInsightPricing shares the gateway's current price and group caches.
func (s *Service) UseInsightPricing(prices *pricing.Service, groups *usergroup.Service) {
	s.prices, s.groups = prices, groups
}

const maxReplayRequests = 100_000

type purchaseInsights struct {
	Plans   []subscription.PlanReplay `json:"plans"`
	TooMany bool                      `json:"tooMany,omitempty"`
}

// Keep this optional computation off the checkout path. Neither query
// parameters nor administrative privileges may select another account.
func (h *Handler) purchaseInsights(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "private, no-store")
	ctx, cancel := context.WithTimeout(r.Context(), 6*time.Second)
	defer cancel()
	out, err := h.svc.purchaseInsights(ctx, auth.PrincipalFrom(ctx).UserID)
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, out)
}

func (s *Service) purchaseInsights(ctx context.Context, owner uuid.UUID) (purchaseInsights, error) {
	out := purchaseInsights{Plans: []subscription.PlanReplay{}}
	if s.prices == nil || s.groups == nil {
		return out, nil
	}
	now := s.now().UTC().Truncate(time.Microsecond)
	plans, err := subscription.ActivePlansTx(ctx, s.pool, now)
	if err != nil || len(plans) == 0 {
		return out, err
	}
	// Replay the same personalized limits shown in the store. Locked offers
	// must not expand the model pool used to score other plans.
	var checker *purchaseChecker
	eligible := plans[:0]
	for _, p := range plans {
		req := p.PurchaseRequirement
		if req.Kind != "" || len(req.MemberLevels) > 0 || len(req.LevelLimits) > 0 {
			if checker == nil {
				member, err := memberTier(ctx, s.pool, owner, now, true)
				if err != nil {
					return out, err
				}
				live, err := subscription.LiveSubscriptionsTx(ctx, s.pool, owner, now)
				if err != nil {
					return out, err
				}
				checker = &purchaseChecker{level: member.level, live: live}
			}
			offer, v, err := checker.offer(ctx, s.pool, owner, now, p, false)
			if err != nil {
				return out, err
			}
			if !v.Met {
				continue
			}
			p = offer
		}
		eligible = append(eligible, p)
	}
	if len(eligible) == 0 {
		return out, nil
	}
	// Only completed, billable platform traffic. A wallet amount may have a
	// member discount, so never reuse that debit for subscription pricing.
	rows, err := s.pool.Query(ctx, `SELECT started_at, COALESCE(NULLIF(served_model,''),model), charge_nano,
		input_tokens,output_tokens,cache_read_tokens,cache_write_tokens,
		image_count,image_input_tokens,audio_seconds,audio_input_tokens,audio_output_tokens,input_characters
		FROM request_logs WHERE user_id=$1 AND started_at >= $2 AND started_at < $3
		AND status_code >= 200 AND status_code < 300
		AND channel_tier='platform' AND (charge_nano>0 OR quota_charge_nano>0)
		ORDER BY started_at,id LIMIT $4`, owner, now.Add(-subscription.ReplayPeriod), now, maxReplayRequests+1)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	var history []subscription.ReplayRequest
	for rows.Next() {
		if len(history) == maxReplayRequests {
			out.TooMany = true
			return out, nil
		}
		var e subscription.ReplayRequest
		u := &e.Usage
		if err := rows.Scan(&e.At, &e.Model, &e.WalletDebit, &u.Input, &u.Output, &u.CacheRead, &u.CacheWrite, &u.Images, &u.ImageInput, &u.AudioSeconds, &u.AudioInput, &u.AudioOutput, &u.Characters); err != nil {
			return out, err
		}
		history = append(history, e)
	}
	if err := rows.Err(); err != nil {
		return out, err
	}
	if len(history) == 0 {
		return out, nil
	}
	group, err := s.groups.ForUser(ctx, owner)
	if err != nil {
		return out, err
	}
	prices := map[string]*pricing.Price{}
	for i := range history {
		if i%256 == 0 && ctx.Err() != nil {
			return out, ctx.Err()
		}
		e := &history[i]
		p, ok := prices[e.Model]
		if !ok {
			p, err = s.prices.Lookup(ctx, pricing.KindSell, e.Model, nil, now)
			if err != nil {
				return out, err
			}
			prices[e.Model] = p
		}
		if p == nil {
			e.Unpriced = true
			continue
		}
		e.Charge, err = p.Compute(e.Usage, e.At, group.Multiplier)
		e.Unpriced = err != nil
	}
	out.Plans, err = subscription.ReplayPlans(ctx, eligible, history, now)
	return out, err
}
