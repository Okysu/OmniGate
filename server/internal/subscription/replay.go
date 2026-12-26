package subscription

import (
	"context"
	"math/big"
	"strings"
	"time"

	"github.com/google/uuid"

	"omnigate/internal/money"
	"omnigate/internal/protocol"
)

// ReplayRequest contains no prompt, response or key. Charge is the current
// pre-weight plan price at the original time of day, not the wallet debit.
type ReplayRequest struct {
	At          time.Time
	Model       string
	Usage       protocol.Usage
	Charge      money.Amount
	WalletDebit money.Amount
	Unpriced    bool
}

const ReplayPeriod = 30 * 24 * time.Hour

// Days runs oldest first in trailing 24h intervals. Only days on which the
// plan's models were used count towards coverage. GroupRequests is the union
// across the offers of the same group and duration, never a sum of their hits.
type PlanReplay struct {
	PlanID          uuid.UUID        `json:"planId"`
	Requests        int              `json:"requests"`
	GroupRequests   int              `json:"groupRequests"`
	WalletOnlyTotal string           `json:"walletOnlyTotal,omitempty"`
	Days            []int            `json:"days"` // 0 idle, 1 covered, 2 at least one request did not fit
	ShortByRule     map[string]int   `json:"shortByRule,omitempty"`
	Recent          RecentMix        `json:"recent"`
	TokenEstimates  map[string]int64 `json:"tokenEstimates,omitempty"`
}

type RecentMix struct {
	Requests  int   `json:"requests"`
	Input     int64 `json:"input"` // includes cache
	Output    int64 `json:"output"`
	CacheRead int64 `json:"cacheRead"`
}

type replayRule struct {
	*compiledRule
	rows   []usageRow
	next   usageRow
	active bool
	// Rolling windows retain one entry per live bucket, in time order.
	rollingTotal Dec
	recent       tokenSample
}

// Keep fixed-point precision through the division. A rule metering both
// media and text cannot be expressed reliably as a single token count.
type tokenSample struct {
	units  Dec
	tokens int64
	count  int
	mixed  bool
}

func (s *tokenSample) add(units Dec, tokens int64, count int, text bool) {
	s.units = s.units.Add(units)
	s.tokens += tokens
	s.count += count
	s.mixed = s.mixed || !text
}

func (s *tokenSample) estimate(balance Dec) int64 {
	if s.mixed || s.count < 5 || s.units.Sign() <= 0 || s.tokens <= 0 {
		return 0
	}
	t := new(big.Int).Mul(big.NewInt(s.tokens), balance.int())
	t.Quo(t, s.units.int())
	if t.Sign() <= 0 || t.BitLen() > 53 {
		return 0
	}
	return t.Int64()
}

func (r *replayRule) stage(start, at time.Time, units Dec) bool {
	r.active = units.Sign() > 0
	if !r.active {
		return true
	}
	var used Dec
	if r.Window.Kind == WindowRolling {
		for len(r.rows) > 0 && !r.rows[0].start.After(at.Add(-r.dur)) {
			r.rollingTotal = r.rollingTotal.Sub(r.rows[0].used)
			r.rows = r.rows[1:]
		}
		used = r.rollingTotal
	} else {
		used = r.state(start, at, r.rows).used
	}
	r.next = usageRow{start: r.recordWindow(start, at, r.rows), updated: at, used: used.Add(units)}
	return r.next.used.Cmp(r.limit) <= 0
}

func (r *replayRule) commit() {
	if !r.active {
		return
	}
	if r.Window.Kind != WindowRolling {
		r.rows = append(r.rows[:0], r.next)
		return
	}
	delta := r.next.used.Sub(r.rollingTotal)
	r.rollingTotal = r.next.used
	if n := len(r.rows); n > 0 && r.rows[n-1].start.Equal(r.next.start) {
		r.rows[n-1].used = r.rows[n-1].used.Add(delta)
	} else {
		r.rows = append(r.rows, usageRow{start: r.next.start, used: delta})
	}
}

// ReplayPlans simulates one fresh subscription per offer. Requests must be
// chronological. It never reserves funds, invokes plugins or records usage.
func ReplayPlans(ctx context.Context, plans []*Plan, history []ReplayRequest, now time.Time) ([]PlanReplay, error) {
	type cohort struct {
		group  string
		period time.Duration
	}
	// Count each model once per cohort, including a model with no current
	// price. Omitting it could make a narrower plan look like a perfect fit.
	type seenModels map[string]int
	groups := make(map[cohort]seenModels)
	var keys []cohort
	out := []PlanReplay{}
	for _, p := range plans {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if p.Hidden || p.Stock == 0 || !p.Purchasable() {
			continue
		}
		period, err := p.Period()
		if err != nil || period < 24*time.Hour || period%(24*time.Hour) != 0 {
			continue
		}
		k := cohort{strings.TrimSpace(p.Group), period}
		if groups[k] == nil {
			groups[k] = seenModels{}
		}
		start := now.Add(-min(period, ReplayPeriod))
		var events []int
		counts := seenModels{}
		for i := range history {
			e := &history[i]
			if !e.At.Before(start) && e.At.Before(now) && covers(p.Models, e.Model) {
				events = append(events, i)
				counts[e.Model]++
			}
		}
		if len(events) == 0 {
			continue
		}
		for m, n := range counts {
			groups[k][m] = n
		}
		item, err := replayPlan(ctx, p, history, events, start, now)
		if err != nil {
			return nil, err
		}
		if item != nil {
			keys = append(keys, k)
			out = append(out, *item)
		}
	}
	for i, k := range keys {
		for _, n := range groups[k] {
			out[i].GroupRequests += n
		}
	}
	return out, nil
}

func replayPlan(ctx context.Context, p *Plan, history []ReplayRequest, events []int, start, now time.Time) (*PlanReplay, error) {
	compiled, err := compileRules(p.Rules)
	if err != nil || len(compiled) == 0 {
		return nil, nil
	}
	rules := make([]replayRule, len(compiled))
	for i, c := range compiled {
		if isCustomMeter(c.Meter) {
			return nil, nil
		}
		rules[i].compiledRule = c
	}
	out := &PlanReplay{PlanID: p.ID, Requests: len(events), Days: make([]int, now.Sub(start)/(24*time.Hour)), ShortByRule: map[string]int{}, TokenEstimates: map[string]int64{}}
	recent := now.Add(-7 * 24 * time.Hour)
	walletOnly := true
	var debit money.Amount
	for j, i := range events {
		if j%256 == 0 && ctx.Err() != nil {
			return nil, ctx.Err()
		}
		e := &history[i]
		if walletOnly {
			debit, err = debit.Add(e.WalletDebit)
			walletOnly = err == nil && e.WalletDebit > 0
		}
		day := int(e.At.Sub(start) / (24 * time.Hour))
		u := e.Usage
		input := u.Input + u.CacheRead + u.CacheWrite
		tokens := input + u.Output
		text := tokens > 0 && u.Images == 0 && u.ImageInput == 0 && u.AudioSeconds == 0 && u.Characters == 0 && u.AudioInput == 0 && u.AudioOutput == 0
		if !e.At.Before(recent) && text {
			out.Recent.Requests++
			out.Recent.Input += input
			out.Recent.Output += u.Output
			out.Recent.CacheRead += u.CacheRead
		}
		fits := true
		for n := range rules {
			r := &rules[n]
			r.active = false
			if !r.appliesTo(e.Model) {
				continue
			}
			if e.Unpriced && r.Meter == MeterCharge {
				return nil, nil
			}
			units := r.units(e.Model, u, e.Charge)
			if !e.At.Before(recent) {
				r.recent.add(units, tokens, 1, text)
			}
			if !r.stage(start, e.At, units) {
				fits = false
				out.ShortByRule[r.ID]++
			}
		}
		// Conservative full coverage: don't count an oversize request as
		// satisfied by a soft-limit overrun. A rejected request consumes no
		// other quota and does not open an unrelated session window.
		if !fits {
			out.Days[day] = 2
			continue
		}
		out.Days[day] = max(out.Days[day], 1)
		for n := range rules {
			rules[n].commit()
		}
	}
	if walletOnly {
		out.WalletOnlyTotal = debit.String()
	}
	for i := range rules {
		r := &rules[i]
		if n := r.recent.estimate(r.limit); n > 0 {
			out.TokenEstimates[r.ID] = n
		}
	}
	return out, nil
}
