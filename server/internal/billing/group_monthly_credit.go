package billing

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/google/uuid"
	"omnigate/internal/money"
	"omnigate/internal/platform/db"
)

const groupCreditDue = ` FROM users u JOIN user_groups g ON g.id=u.group_id
	WHERE u.id IN (SELECT id FROM workspace_group_recipients) AND u.status='active' AND g.monthly_credit_nano>0
	AND NOT EXISTS (SELECT 1 FROM group_monthly_grants grant_log WHERE grant_log.group_id=g.id AND grant_log.user_id IN (SELECT w.id FROM workspace_directory w WHERE w.person_id=(SELECT person_id FROM workspace_directory WHERE id=u.id)) AND grant_log.grant_month=$1)
	AND NOT EXISTS (SELECT 1 FROM group_applications a WHERE a.group_id=g.id AND a.user_id=u.id AND a.status='approved' AND a.valid_until <= $2)`

func (s *Service) RefreshGroupCredits(ctx context.Context, now time.Time) error {
	month := now.In(time.FixedZone("北京时间", 8*60*60)).Format("2006-01")
	rows, err := s.pool.Query(ctx, "SELECT u.id"+groupCreditDue+" ORDER BY u.id", month, now.UTC())
	if err != nil {
		return err
	}
	ids, err := db.CollectRows[uuid.UUID](rows)
	if err != nil {
		return err
	}
	var firstErr error
	for _, uid := range ids {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err := s.grantGroupCredit(ctx, uid, month, now.UTC()); err != nil && firstErr == nil {
			firstErr = fmt.Errorf("grant monthly credit to %s: %w", uid, err)
		}
	}
	return firstErr
}

func (s *Service) grantGroupCredit(ctx context.Context, uid uuid.UUID, month string, now time.Time) error {
	var wallet *walletRow
	err := db.InTx(ctx, s.pool, func(tx db.Tx) error {
		var gid uuid.UUID
		var groupName string
		var amount int64
		err := tx.QueryRow(ctx, "SELECT g.id,g.name,g.monthly_credit_nano"+groupCreditDue+" AND u.id=$3 FOR SHARE", month, now, uid).Scan(&gid, &groupName, &amount)
		if db.IsNoRows(err) {
			return nil
		}
		if err != nil {
			return err
		}
		wallet, err = s.lockWallet(ctx, tx, uid, true)
		if err != nil {
			return err
		}
		note := groupName + " · " + month + " 月度赠金"
		ref := "group-monthly/" + gid.String() + "/" + uid.String() + "/" + month
		entry, err := s.applyLedger(ctx, tx, wallet, KindGrant, money.Amount(amount), RefAdmin, ref, &note, nil)
		if err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `INSERT INTO group_monthly_grants(group_id,user_id,grant_month,ledger_id) VALUES ($1,$2,$3,$4) ON CONFLICT DO NOTHING`, gid, uid, month, entry.ID)
		if err != nil {
			return err
		}
		// Roll the provisional ledger entry back if another worker won this month.
		if tag.RowsAffected() == 0 {
			return errGroupCreditGranted
		}
		return nil
	})
	if errors.Is(err, errGroupCreditGranted) {
		return nil
	}
	if err == nil {
		s.dispatch(ctx, wallet)
	}
	return err
}

var errGroupCreditGranted = errors.New("group monthly credit already granted")
