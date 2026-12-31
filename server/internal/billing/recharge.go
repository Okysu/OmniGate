package billing

import (
	"context"
	"time"

	"github.com/google/uuid"
	"omnigate/internal/identity"
	"omnigate/internal/money"
	"omnigate/internal/platform/db"
)

// recharge is real money added to a wallet: a redeemed balance code, or an
// admin credit marked as a real recharge. Gifts, plain adjustments, rebates
// and refunded manual recharges are not recharges.
type recharge struct {
	user   uuid.UUID
	at     time.Time
	amount money.Amount
	// settled is set on manual recharges whose activity rewards were handled
	// outside the activity system up to that moment.
	settled *time.Time
}

// manualRecharges matches the ledger, so that only credits that reached the
// wallet count.
const manualRecharges = `membership_entries m
 JOIN ledger_entries ml ON ml.id=m.id AND ml.kind='adjust' AND ml.ref_type='admin' AND ml.amount_nano>0
 WHERE NOT EXISTS (SELECT 1 FROM membership_entries undo WHERE undo.reversal_of=m.id)`

// recharges lists the recharges of the person's workspaces, oldest first.
func recharges(ctx context.Context, q db.Querier, user uuid.UUID) ([]recharge, error) {
	owned := identity.WorkspaceIDs("$1")
	rows, err := q.Query(ctx, `SELECT user_id,created_at,amount_nano,settled_at FROM (
 SELECT d.id,d.user_id,d.created_at,l.amount_nano,NULL AS settled_at FROM redemptions d
 JOIN redeem_batches b ON b.id=d.batch_id AND b.kind='wallet_credit'
 JOIN ledger_entries l ON l.id=d.ledger_entry_id AND l.kind='grant' AND l.ref_type='redeem' AND l.amount_nano>0
 JOIN wallets w ON w.id=l.wallet_id AND w.user_id=d.user_id
 WHERE d.user_id IN `+owned+`
 UNION ALL SELECT m.id,m.user_id,m.created_at,ml.amount_nano,m.settled_at FROM `+manualRecharges+` AND m.user_id IN `+owned+`
 ) r ORDER BY created_at,id`, user)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []recharge
	for rows.Next() {
		var r recharge
		var n int64
		if err = rows.Scan(&r.user, &r.at, &n, &r.settled); err != nil {
			return nil, err
		}
		r.amount = money.Amount(n)
		out = append(out, r)
	}
	return out, rows.Err()
}

// rechargeSum is what counts towards an accumulated recharge activity.
type rechargeSum struct {
	total money.Amount
	// Up to the last settled entry: everything, and what the activity system
	// had already seen by itself. The difference was rewarded by hand.
	settledAll, settledSeen money.Amount
}

func sumRecharges(list []recharge, user uuid.UUID, from, to time.Time) (rechargeSum, error) {
	var out rechargeSum
	var err error
	var cut time.Time
	in := func(r recharge) bool { return r.user == user && !r.at.Before(from) && !r.at.After(to) }
	for _, r := range list {
		if in(r) && r.settled != nil && r.settled.After(cut) {
			cut = *r.settled
		}
	}
	for _, r := range list {
		if !in(r) {
			continue
		}
		if out.total, err = out.total.Add(r.amount); err != nil {
			return out, err
		}
		if r.at.After(cut) {
			continue
		}
		out.settledAll += r.amount
		if r.settled == nil {
			out.settledSeen += r.amount
		}
	}
	return out, nil
}

// grants is how many times the threshold was reached, without the grants that
// were already handled by hand.
func (s rechargeSum) grants(threshold money.Amount, limit int) int {
	reached := func(v money.Amount) int { return int(min(v/threshold, money.Amount(limit))) }
	return reached(s.total) - (reached(s.settledAll) - reached(s.settledSeen))
}
