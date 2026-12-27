package billing

import (
	"context"
	"encoding/json"
	"math"
	"time"

	"github.com/google/uuid"

	"omnigate/internal/money"
	"omnigate/internal/platform/db"
	"omnigate/internal/subscription"
)

type paidTerm struct {
	start, end time.Time
	value      money.Amount
}

func remainingValue(terms []paidTerm, now, expiry time.Time) (money.Amount, error) {
	var total money.Amount
	for _, s := range terms {
		left, right := s.start, s.end
		if left.Before(now) {
			left = now
		}
		if right.After(expiry) {
			right = expiry
		}
		if !right.After(left) {
			continue
		}
		v, err := s.value.MulDiv(int64(right.Sub(left)), int64(s.end.Sub(s.start)))
		if err != nil {
			return 0, err
		}
		total, err = total.Add(v)
		if err != nil {
			return 0, err
		}
	}
	const cent money.Amount = 10000000
	return total / cent * cent, nil
}

// Orders before segment tracking were accompanied by an audit record with the
// resulting expiry. Never assign value to an administrator's free extension.
func paidTerms(ctx context.Context, q db.Querier, id uuid.UUID) ([]paidTerm, error) {
	rows, err := q.Query(ctx, `SELECT p.id,p.action,p.created_at,p.price_nano,l.duration,s.purchase_id,s.starts_at,s.ends_at,s.basis_nano
 FROM plan_purchases p JOIN plans l ON l.id=p.plan_id LEFT JOIN purchase_segments s ON s.purchase_id=p.id
 WHERE p.subscription_id=$1 ORDER BY p.created_at,p.id`, id)
	if err != nil {
		return nil, err
	}
	type order struct {
		id         uuid.UUID
		action     string
		at         time.Time
		price      int64
		period     string
		tracked    *uuid.UUID
		start, end *time.Time
		basis      *int64
	}
	var orders []order
	legacy := false
	for rows.Next() {
		var o order
		if err = rows.Scan(&o.id, &o.action, &o.at, &o.price, &o.period, &o.tracked, &o.start, &o.end, &o.basis); err != nil {
			rows.Close()
			return nil, err
		}
		orders = append(orders, o)
		legacy = legacy || o.tracked == nil
	}
	rows.Close()
	if err = rows.Err(); err != nil {
		return nil, err
	}
	ends := map[uuid.UUID]time.Time{}
	if legacy {
		rows, err = q.Query(ctx, "SELECT metadata FROM audit_logs WHERE action='subscription.purchase' AND resource_id=$1", id.String())
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		for rows.Next() {
			var raw []byte
			if err = rows.Scan(&raw); err != nil {
				return nil, err
			}
			var md struct {
				PurchaseID uuid.UUID
				EndsAt     time.Time
			}
			if json.Unmarshal(raw, &md) == nil {
				ends[md.PurchaseID] = md.EndsAt
			}
		}
		if err = rows.Err(); err != nil {
			return nil, err
		}
	}
	var terms []paidTerm
	for _, o := range orders {
		if o.tracked != nil {
			if o.action != "renew" {
				terms = nil
			}
			terms = append(terms, paidTerm{*o.start, *o.end, money.Amount(*o.basis)})
			continue
		}
		period, err := subscription.ParsePeriod(o.period)
		if err != nil {
			return nil, err
		}
		start, end := o.at, ends[o.id]
		value := money.Amount(o.price)
		if o.action == subscription.PurchaseRenew {
			if !end.IsZero() {
				start = end.Add(-period)
				if start.Before(o.at) {
					start = o.at
				}
			} else if len(terms) > 0 && terms[len(terms)-1].end.After(start) {
				start = terms[len(terms)-1].end
			}
		} else {
			if o.action == subscription.PurchaseUpgrade && len(terms) > 0 {
				credit, e := remainingValue(terms, o.at, terms[len(terms)-1].end)
				if e != nil {
					return nil, e
				}
				value, e = value.Add(credit)
				if e != nil {
					return nil, e
				}
			}
			terms = nil
		}
		if end.IsZero() {
			end = start.Add(period)
		}
		terms = append(terms, paidTerm{start, end, value})
	}
	return terms, nil
}

// PaidThrough uses the same payment evidence as upgrade credit, including
// pre-segment orders. A free extension between paid periods breaks continuity.
func PaidThrough(ctx context.Context, q db.Querier, id uuid.UUID, now time.Time) (time.Time, error) {
	terms, err := paidTerms(ctx, q, id)
	if err != nil {
		return time.Time{}, err
	}
	end := now
	for _, term := range terms {
		if term.value > 0 && !term.start.After(end) && term.end.After(end) {
			end = term.end
		}
	}
	return end, nil
}

// Compare final amounts after the campaign cap and member rounding. On a tie
// the member already has the same price, so leave limited stock for others.
func purchasePrice(p *subscription.Plan, level MemberLevel, action string, offer *Campaign) (money.Amount, bool) {
	list := *p.ListPrice
	price := list
	if action == subscription.PurchaseNew && offer != nil {
		price = discountPrice(list)
	}
	if mp := level.price(p.Group, action, list); mp < list && mp <= price {
		return mp, true
	}
	return price, false
}

func upgradePrice(p *subscription.Plan, level MemberLevel, credit money.Amount, now time.Time) (subscription.UpgradeQuote, bool, error) {
	d, e := p.Period()
	if e != nil {
		return subscription.UpgradeQuote{}, false, e
	}
	// QuoteUpgrade caps its period count. A larger credit must not lead to a
	// zero/negative debit, lost credit, or overflow in the period calculation.
	price := *p.ListPrice
	if price <= 0 || d <= 0 || credit/price >= subscription.MaxPeriods ||
		credit/price+1 > math.MaxInt64/price ||
		int64(credit/price+1) > math.MaxInt64/int64(d) {
		return subscription.UpgradeQuote{}, false, subscription.NotAnUpgradeError("剩余价值过高，请稍后再升级")
	}
	q, e := subscription.QuoteUpgrade(*p.ListPrice, d, credit, time.Second, time.Second, now)
	base := q.Price
	q.Price = level.price(p.Group, subscription.PurchaseUpgrade, base)
	return q, q.Price < base, e
}

func saveTerm(ctx context.Context, tx db.Tx, id uuid.UUID, sub *subscription.Subscription, p *subscription.Plan, action string, price, credit money.Amount, now time.Time) error {
	start := now
	if action == subscription.PurchaseRenew {
		d, e := p.Period()
		if e != nil {
			return e
		}
		start = sub.EndsAt.Add(-d)
	}
	basis, e := price.Add(credit)
	if e != nil {
		return e
	}
	_, e = tx.Exec(ctx, `INSERT INTO purchase_segments(purchase_id,subscription_id,starts_at,ends_at,basis_nano) VALUES($1,$2,$3,$4,$5)`, id, sub.ID, start, sub.EndsAt, int64(basis))
	return e
}
