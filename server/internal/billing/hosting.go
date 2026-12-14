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
func (s *Service) CreditHosting(ctx context.Context, requestID string, channelID, recipient uuid.UUID, shareBPS int, quota bool) error {
	if shareBPS <= 0 || shareBPS > 10000 {
		return nil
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
