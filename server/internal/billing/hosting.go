package billing

import (
	"context"
	"errors"

	"github.com/google/uuid"

	"omnigate/internal/money"
	"omnigate/internal/platform/db"
)

// CreditHosting pays a share of a posted debit or quota charge. The request
// reference is unique for hosting credits, including when a journal is replayed.
func (s *Service) CreditHosting(ctx context.Context, requestID string, channelID, recipient uuid.UUID, shareBPS int, quota bool, base *money.Amount) error {
	if shareBPS <= 0 || shareBPS > 10000 {
		return nil
	}
	if base != nil {
		return s.creditHostingListAmount(ctx, requestID, channelID, recipient, shareBPS, *base)
	}
	query := `SELECT -amount_nano FROM ledger_entries WHERE ref_type='request' AND ref_id=$1 AND kind='charge'`
	if quota {
		query = `SELECT quota_charge_nano FROM subscription_charges WHERE request_id=$1`
	}
	var payerCharge int64
	if err := s.pool.QueryRow(ctx, query, requestID).Scan(&payerCharge); db.IsNoRows(err) {
		// Wallet enforcement can be disabled, in which case no charge posts.
		return nil
	} else if err != nil {
		return err
	}
	credit, err := money.Amount(payerCharge).MulDiv(int64(shareBPS), 10000)
	if err != nil || credit <= 0 {
		return err
	}
	var wallet *walletRow
	err = db.InTx(ctx, s.pool, func(tx db.Tx) error {
		var err error
		wallet, err = s.lockWallet(ctx, tx, recipient, true)
		if err != nil {
			return err
		}
		note := "托管渠道分成 · " + channelID.String()
		_, err = s.applyLedger(ctx, tx, wallet, KindAdjust, credit, RefRequest, requestID, &note, nil)
		if errors.Is(err, errDuplicateCharge) {
			return nil
		}
		return err
	})
	if err == nil {
		s.dispatch(ctx, wallet)
	}
	return err
}

func (s *Service) creditHostingListAmount(ctx context.Context, requestID string, channelID, recipient uuid.UUID, shareBPS int, base money.Amount) error {
	expected, err := base.MulDiv(int64(shareBPS), 10000)
	if err != nil || expected <= 0 {
		return err
	}
	var wallet *walletRow
	err = db.InTx(ctx, s.pool, func(tx db.Tx) error {
		var err error
		wallet, err = s.lockWallet(ctx, tx, recipient, true)
		if err != nil {
			return err
		}
		_, err = s.reconcileHosting(ctx, tx, wallet, requestID, channelID, expected, nil)
		return err
	})
	if err == nil {
		s.dispatch(ctx, wallet)
	}
	return err
}

// The wallet lock serializes normal settlement, replay and historical credits.
// Keep the original request reference so an older journal entry cannot pay it again.
func (s *Service) reconcileHosting(ctx context.Context, tx db.Tx, wallet *walletRow, requestID string, channelID uuid.UUID, expected money.Amount, actorID *uuid.UUID) (money.Amount, error) {
	paid, original, err := hostingPaid(ctx, tx, requestID, wallet.userID)
	if err != nil || paid >= expected {
		return 0, err
	}
	ref := requestID
	note := "托管渠道分成 · " + channelID.String()
	if original {
		ref += hostingDifferenceSuffix
	}
	if actorID != nil {
		note = "托管渠道分成补发 · " + channelID.String()
	}
	delta := expected - paid
	_, err = s.applyLedger(ctx, tx, wallet, KindAdjust, delta, RefRequest, ref, &note, actorID)
	if errors.Is(err, errDuplicateCharge) {
		return 0, nil
	}
	if err != nil {
		return 0, err
	}
	return delta, nil
}

const hostingDifferenceSuffix = "/hosting-difference"

func hostingPaid(ctx context.Context, q db.Querier, requestID string, recipient uuid.UUID) (money.Amount, bool, error) {
	rows, err := q.Query(ctx, `SELECT l.ref_id, l.amount_nano, w.user_id FROM ledger_entries l
 JOIN wallets w ON w.id=l.wallet_id WHERE l.ref_type='request' AND l.kind='adjust' AND l.ref_id IN ($1,$2)`,
		requestID, requestID+hostingDifferenceSuffix)
	if err != nil {
		return 0, false, err
	}
	defer rows.Close()
	var paid money.Amount
	var original bool
	for rows.Next() {
		var ref string
		var amount money.Amount
		var owner uuid.UUID
		if err := rows.Scan(&ref, &amount, &owner); err != nil {
			return 0, false, err
		}
		if owner != recipient {
			return 0, false, errors.New("hosting credit belongs to another recipient")
		}
		original = original || ref == requestID
		paid, err = paid.Add(amount)
		if err != nil {
			return 0, false, err
		}
	}
	return paid, original, rows.Err()
}
