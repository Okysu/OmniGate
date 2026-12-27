package subscription

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/google/uuid"

	"omnigate/internal/apperr"
	"omnigate/internal/identity"
	"omnigate/internal/platform/db"
	"omnigate/internal/platform/httpx"
)

const (
	defaultFlexBPS          = 2000
	defaultFlexCooldownDays = 30
	defaultFlexTriggerBPS   = 8000
	flexActive              = "active"
	flexDeducted            = "deducted"
)

// WeeklyFlexTerms are set by the plan and frozen when the user accepts an
// offer. A later plan edit must not change an advance or restart its cooldown.
type WeeklyFlexTerms struct {
	BPS          int `json:"bps"`
	CooldownDays int `json:"cooldownDays"`
	TriggerBPS   int `json:"triggerBps"`
}

// Before configurable thresholds, activation required an exhausted week.
func legacyFlexTerms() WeeklyFlexTerms {
	return WeeklyFlexTerms{BPS: 2000, CooldownDays: 30, TriggerBPS: 10000}
}

func (t WeeklyFlexTerms) reached(used, base Dec) bool {
	// Compare exact amounts, including when the cutoff falls between nano units.
	return used.Mul(DecInt(10000)).Cmp(base.Mul(DecInt(int64(t.TriggerBPS)))) >= 0
}

func weeklyRule(rules []Rule) bool {
	if len(rules) != 1 {
		return false
	}
	r := rules[0]
	d, err := ParseWindowDuration(r.Window.Duration)
	return r.Meter == MeterCharge && len(r.Models) == 0 && r.Window.Kind == WindowSession && err == nil && d == 7*24*time.Hour
}

// flexState is locked together with the subscription, not a second balance.
// Only usage in excess of the ordinary allowance is stored here. The next
// session starts on first use, potentially much later than the original reset.
type flexState struct {
	WeeklyFlexTerms
	RuleID      string     `json:"ruleId"`
	ActivatedAt time.Time  `json:"activatedAt"`
	Start       time.Time  `json:"start"`
	Next        *time.Time `json:"next,omitempty"`
	NextEnd     *time.Time `json:"nextEnd,omitempty"`
	Cap         string     `json:"cap"`
	Spent       string     `json:"spent"`
	cap, spent  Dec
}

func (f *flexState) decode(raw string) error {
	f.WeeklyFlexTerms = legacyFlexTerms()
	if err := json.Unmarshal([]byte(raw), f); err != nil {
		return err
	}
	var err error
	if f.cap, err = ParseDec(f.Cap); err != nil {
		return err
	}
	if f.spent, err = ParseDec(f.Spent); err != nil {
		return err
	}
	if f.cap.Sign() <= 0 || f.spent.Sign() < 0 || f.spent.Cmp(f.cap) > 0 || f.Start.IsZero() || f.ActivatedAt.Before(f.Start) {
		return fmt.Errorf("invalid weekly transfer")
	}
	return nil
}

func (f *flexState) availableAt() time.Time {
	return f.ActivatedAt.Add(time.Duration(f.CooldownDays) * 24 * time.Hour)
}

func (f *flexState) save(ctx context.Context, q db.Querier, id uuid.UUID) error {
	f.Cap, f.Spent = f.cap.String(), f.spent.String()
	raw, err := json.Marshal(f)
	if err != nil {
		return err
	}
	_, err = q.Exec(ctx, `UPDATE subscriptions SET flex_activated_at=$2,flex_state=$3 WHERE id=$1`, id, f.ActivatedAt, string(raw))
	return err
}

// Reject a reduction that could leave the next session with no quota and
// therefore no way to start its own reset clock.
func (sub *Subscription) checkFlexLimit(id, limit string, now time.Time) error {
	f := sub.flex
	if f == nil || f.RuleID != id || f.NextEnd != nil && !now.Before(*f.NextEnd) {
		return nil
	}
	if value, err := ParseDec(limit); err == nil && value.Cmp(f.cap) <= 0 {
		return invalid(map[string]any{"limit": "基础上限须大于本期已开启的弹性额度 " + f.Cap})
	}
	return nil
}

func (f *flexState) apply(st *ruleState, at time.Time) {
	if at.Before(f.ActivatedAt) {
		return
	}
	switch {
	case st.windowStart != nil && st.windowStart.Equal(f.Start):
		// A pre-activation soft overrun must not consume the advance.
		if st.used.Cmp(st.limit) > 0 {
			st.used = st.limit
		}
		st.used = st.used.Add(f.spent)
		st.limit = st.limit.Add(f.cap)
		st.flexMode = flexActive
	case f.Next == nil || (st.windowStart != nil && st.windowStart.Equal(*f.Next)):
		if f.spent.Sign() > 0 {
			st.limit = maxDec(Dec{}, st.limit.Sub(f.spent))
			st.flexMode = flexDeducted
		}
	}
}

// settle runs after the request-id insert in the same transaction. Existing
// soft overruns are never transferred as debt, even for concurrent requests.
func (f *flexState) settle(ctx context.Context, tx db.Tx, id uuid.UUID, r *compiledRule, ws, at time.Time, rows []usageRow, units Dec) (Dec, error) {
	if at.Before(f.ActivatedAt) || ws.Before(f.Start) {
		return units, nil
	}
	if !ws.Equal(f.Start) {
		if f.Next != nil {
			return units, nil
		}
		f.Next, f.NextEnd = &ws, ptr(ws.Add(r.dur))
		if row, ok := r.activeSession(at, rows); ok {
			f.NextEnd = ptr(row.expires(r.dur))
		}
		return units, f.save(ctx, tx, id)
	}
	row, ok := r.activeSession(at, rows)
	if !ok {
		return units, nil
	}
	// Spend ordinary quota first, both after early activation and after a reset.
	free := maxDec(Dec{}, r.limit.Sub(row.used))
	draw := units.Sub(free)
	left := f.cap.Sub(f.spent)
	if draw.Cmp(left) > 0 {
		draw = left
	}
	if draw.Sign() <= 0 {
		return units, nil
	}
	f.spent = f.spent.Add(draw)
	return units.Sub(draw), f.save(ctx, tx, id)
}

// WeeklyFlexView distinguishes a possible transfer from an actual one. The
// ordinary limit is always retained for plan edits and subsequent windows.
type WeeklyFlexView struct {
	WeeklyFlexTerms
	Status      string     `json:"status"`
	BaseLimit   string     `json:"baseLimit"`
	Cap         string     `json:"cap"`
	Spent       string     `json:"spent"`
	NextLimit   string     `json:"nextLimit"`
	AvailableAt *time.Time `json:"availableAt,omitempty"`
}

func (r *compiledRule) viewUsage(st ruleState) RuleUsage {
	v := RuleUsage{Rule: r.Rule, Used: st.used.String(), Remaining: maxDec(st.limit.Sub(st.used), Dec{}).String(),
		WindowStart: st.windowStart, ResetsAt: st.resetsAt, Exceeded: st.exceeded}
	if st.flexMode != "" {
		f := r.flex
		v.Limit = st.limit.String()
		next := r.limit
		if st.flexMode == flexActive {
			next = maxDec(Dec{}, next.Sub(f.spent))
		}
		v.WeeklyFlex = &WeeklyFlexView{WeeklyFlexTerms: f.WeeklyFlexTerms, Status: st.flexMode, BaseLimit: r.Limit, Cap: f.Cap, Spent: f.Spent, NextLimit: next.String(), AvailableAt: ptr(f.availableAt())}
	}
	return v
}

func flexCandidate(v *SubscriptionView, now time.Time) bool {
	if !v.flexEnabled || v.BenefitGroupID != nil || v.Status != StatusActive || now.Before(v.StartsAt) || len(v.Rules) != 1 {
		return false
	}
	r := v.Rules[0]
	return r.WeeklyFlex == nil && r.WindowStart != nil && !r.WindowStart.After(now) && r.ResetsAt != nil && r.ResetsAt.After(now) && r.ResetsAt.Before(v.EndsAt)
}

// The account (including linked workspaces) shares one cooldown. Its length
// comes from the most recent activation, even after switching or ending plans.
func flexCooldownUntil(ctx context.Context, q db.Querier, uid uuid.UUID) (time.Time, error) {
	var raw string
	err := q.QueryRow(ctx, `SELECT flex_state FROM subscriptions WHERE user_id IN `+identity.WorkspaceIDs("$1")+`
		AND flex_activated_at IS NOT NULL ORDER BY flex_activated_at DESC LIMIT 1`, uid).Scan(&raw)
	if db.IsNoRows(err) {
		return time.Time{}, nil
	}
	if err != nil {
		return time.Time{}, err
	}
	var last flexState
	if err := last.decode(raw); err != nil {
		return time.Time{}, err
	}
	return last.availableAt(), nil
}

func (s *Service) flexOffer(ctx context.Context, q db.Querier, v *SubscriptionView, now, until time.Time) (*WeeklyFlexView, error) {
	if s.PaidThrough == nil || !flexCandidate(v, now) {
		return nil, nil
	}
	r := v.Rules[0]
	paid, err := s.PaidThrough(ctx, q, v.ID, now)
	if err != nil || !paid.After(*r.ResetsAt) {
		return nil, err
	}
	base, err := ParseDec(r.Limit)
	if err != nil {
		return nil, err
	}
	used, err := ParseDec(r.Used)
	if err != nil {
		return nil, err
	}
	// 1 basis point = 0.0001 = 100,000 nano units.
	cap := base.Mul(DecNano(int64(v.flexTerms.BPS) * 100_000))
	if cap.Sign() <= 0 || cap.Cmp(base) >= 0 {
		return nil, nil
	}
	offer := &WeeklyFlexView{WeeklyFlexTerms: v.flexTerms, Status: "available", BaseLimit: r.Limit, Cap: cap.String(), Spent: "0", NextLimit: base.Sub(cap).String()}
	switch {
	case until.After(now):
		offer.Status, offer.AvailableAt = "cooldown", ptr(until)
	case !v.flexTerms.reached(used, base):
		offer.Status = "standby"
	case s.CheckFlexSupply != nil:
		ok, err := s.CheckFlexSupply(ctx, q, v.Models, now)
		if err != nil {
			return nil, err
		}
		if !ok {
			offer.Status = "paused"
		}
	}
	return offer, nil
}

// No eligibility or supply queries in gateway admission or settlement.
func (s *Service) addFlexOffers(ctx context.Context, uid uuid.UUID, views []*SubscriptionView) {
	now := dbTime(s.now())
	var until time.Time
	loaded := false
	for _, v := range views {
		if !flexCandidate(v, now) {
			continue
		}
		var err error
		if !loaded {
			until, err = flexCooldownUntil(ctx, s.pool, uid)
			if err != nil {
				s.log.Warn("weekly flex cooldown unavailable", "err", err)
				return
			}
			loaded = true
		}
		v.Rules[0].WeeklyFlex, err = s.flexOffer(ctx, s.pool, v, now, until)
		if err != nil {
			s.log.Warn("weekly flex offer unavailable", "err", err)
		}
	}
}

type WeeklyFlexInput struct {
	WeeklyFlexTerms
	RuleID string    `json:"ruleId"`
	Start  time.Time `json:"windowStart"`
	Reset  time.Time `json:"resetsAt"`
	Limit  string    `json:"limit"`
}

func (s *Service) ActivateWeeklyFlex(ctx context.Context, actor Actor, id uuid.UUID, in WeeklyFlexInput, meta RequestMeta) (*SubscriptionView, error) {
	var view *SubscriptionView
	err := db.InTx(ctx, s.pool, func(tx db.Tx) error {
		// A linked account can own several workspaces. Serialize the cooldown
		// across them, but authorize the subscription in this workspace only.
		var person uuid.UUID
		if err := tx.QueryRow(ctx, "SELECT person_id FROM workspace_directory WHERE id=$1", actor.ID).Scan(&person); err != nil {
			return err
		}
		if err := LockUser(ctx, tx, person); err != nil {
			return err
		}
		sub, err := getSub(ctx, tx, id, true)
		if err != nil {
			return err
		}
		if sub.UserID != actor.ID {
			return apperr.NotFound("订阅")
		}
		now := dbTime(s.now())
		current, err := DescribeTx(ctx, tx, sub, now)
		if err != nil {
			return err
		}
		conflict := apperr.New(apperr.KindConflict, "weekly_flex_unavailable", "暂时无法开启弹性周额度，请刷新订阅后查看")
		if !flexCandidate(current, now) {
			return conflict
		}
		r := current.Rules[0]
		if in.RuleID != r.ID || in.Limit != r.Limit || !in.Start.Equal(*r.WindowStart) || !in.Reset.Equal(*r.ResetsAt) {
			return conflict
		}
		// Older clients can still activate at exhaustion. Early activation
		// requires the exact threshold shown when the offer was confirmed.
		if in.TriggerBPS == 0 && r.Exceeded {
			if in.WeeklyFlexTerms == (WeeklyFlexTerms{}) {
				in.WeeklyFlexTerms = legacyFlexTerms()
			}
			in.TriggerBPS = current.flexTerms.TriggerBPS
		}
		if current.flexTerms != in.WeeklyFlexTerms {
			return conflict
		}
		until, err := flexCooldownUntil(ctx, tx, actor.ID)
		if err != nil {
			return err
		}
		offer, err := s.flexOffer(ctx, tx, current, now, until)
		if err != nil {
			return err
		}
		if offer == nil || offer.Status != "available" {
			return conflict
		}
		sub.flex = &flexState{WeeklyFlexTerms: offer.WeeklyFlexTerms, RuleID: r.ID, ActivatedAt: now, Start: *r.WindowStart, cap: MustDec(offer.Cap)}
		if err := sub.flex.save(ctx, tx, id); err != nil {
			return err
		}
		if view, err = DescribeTx(ctx, tx, sub, now); err != nil {
			return err
		}
		return s.audit(ctx, tx, actor, meta, ActionWeeklyFlex, "subscription", id.String(), map[string]any{
			"planId": sub.PlanID, "ruleId": r.ID, "windowStart": r.WindowStart, "resetsAt": r.ResetsAt, "cap": offer.Cap, "limit": r.Limit, "activatedAt": now,
			"weeklyFlexBps": offer.BPS, "weeklyFlexCooldownDays": offer.CooldownDays, "weeklyFlexTriggerBps": offer.TriggerBPS,
			"availableAt": sub.flex.availableAt(),
		})
	})
	if err != nil {
		return nil, err
	}
	return view, nil
}

func (h *Handler) activateWeeklyFlex(w http.ResponseWriter, r *http.Request) {
	id, err := uuid.Parse(chi.URLParam(r, "id"))
	if err != nil {
		httpx.WriteError(w, r, apperr.NotFound("订阅"))
		return
	}
	var in WeeklyFlexInput
	if err := httpx.DecodeJSON(r, &in); err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	v, err := h.svc.ActivateWeeklyFlex(r.Context(), actor(r), id, in, meta(r))
	if err != nil {
		httpx.WriteError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, v)
}
