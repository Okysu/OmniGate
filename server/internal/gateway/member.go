package gateway

import (
	"context"
	"time"

	"github.com/google/uuid"

	"omnigate/internal/pricing"
)

// Snapshot the wallet entitlement once at admission, also for deferred Edge receipts.
type walletMembership interface {
	MemberWallet(context.Context, uuid.UUID, time.Time) (int, error)
}

func (g *Gateway) admissionRate(ctx context.Context, st *reqState, hosted bool) (pricing.Multiplier, error) {
	// A later attempt may switch between hosted and ordinary channels.
	// Snapshot eligibility once and apply the exclusion per attempt.
	if st.member == 0 {
		rate := pricing.One
		if provider, ok := g.billing.(walletMembership); ok && st.groupMultiplier() >= pricing.One {
			pct, err := provider.MemberWallet(ctx, st.auth.UserID, st.start)
			if err != nil {
				return 0, err
			}
			if pct > 0 && pct < 100 {
				rate = pricing.Multiplier(pct) * (pricing.One / 100)
			}
		}
		st.member = rate
	}
	if hosted {
		return 0, nil
	}
	return st.member, nil
}

// Prefer the lower discount without mutating the shared price. Peak
// surcharges still multiply the discounted wallet price.
func memberPrice(p *pricing.Price, at time.Time, group, member pricing.Multiplier) (*pricing.Price, pricing.Multiplier) {
	if member <= 0 || member >= pricing.One || group < pricing.One {
		return p, group
	}
	slot := p.ScheduleMultiplier(at)
	if slot < pricing.One {
		if slot <= member {
			return p, group
		}
		copyPrice := *p
		copyPrice.Schedule = nil
		p = &copyPrice
	}
	// Split at the decimal point so a 100x group cannot overflow int64.
	scaled := group/pricing.One*member + (group%pricing.One*member+pricing.One/2)/pricing.One
	return p, scaled
}

func (st *reqState) walletRate() pricing.Multiplier {
	if st.subscription != nil || st.hosting != nil {
		return 0
	}
	return st.member
}
