package identity

import (
	"context"
	"time"

	"github.com/google/uuid"
	"omnigate/internal/apperr"
	"omnigate/internal/platform/db"
)

// WorkspaceIDs is a SQL subquery. The caller supplies the user ID expression.
func WorkspaceIDs(user string) string {
	return "(SELECT id FROM users WHERE id=" + user + " UNION SELECT peer.workspace_id FROM workspace_links me JOIN workspace_links peer ON peer.person_id=me.person_id WHERE me.workspace_id=" + user + ")"
}

// SuspendedSibling checks indexed links only. Unlinked accounts retain their own status.
func SuspendedSibling(user, now string) string {
	return "EXISTS (SELECT 1 FROM workspace_links me JOIN workspace_links peer ON peer.person_id=me.person_id JOIN users suspended ON suspended.id=peer.workspace_id WHERE me.workspace_id=" + user + " AND suspended.id<>me.workspace_id AND suspended.status='disabled' AND (suspended.disabled_until IS NULL OR suspended.disabled_until>" + now + "))"
}

// ActiveSuspension prioritizes the login's own ban over linked workspaces.
func (s *Store) ActiveSuspension(ctx context.Context, login uuid.UUID, now time.Time) (uuid.UUID, string, error) {
	var id uuid.UUID
	var key string
	err := s.pool.QueryRow(ctx, `SELECT id,suspension_id FROM users WHERE id IN `+WorkspaceIDs("$1")+` AND status='disabled' AND (disabled_until IS NULL OR disabled_until>$2) ORDER BY CASE WHEN id=$1 THEN 0 ELSE 1 END,id LIMIT 1`, login, now).Scan(&id, &key)
	return id, key, err
}

func (s *Store) PersonDisabled(ctx context.Context, uid uuid.UUID, now time.Time) (bool, error) {
	var disabled bool
	err := s.pool.QueryRow(ctx, "SELECT "+SuspendedSibling("$1", "$2"), uid, now).Scan(&disabled)
	return disabled, err
}

func (s *Store) SwitchWorkspace(ctx context.Context, current, session, target uuid.UUID, now time.Time) error {
	tag, err := s.pool.Exec(ctx, `UPDATE sessions SET user_id=$3 WHERE id=$1 AND user_id=$2 AND revoked_at IS NULL AND expires_at>$4 AND $3 IN `+WorkspaceIDs("$2")+` AND EXISTS(SELECT 1 FROM users WHERE id=$3 AND (status='active' OR disabled_until<=$4)) AND NOT `+SuspendedSibling("$3", "$4"), session, current, target, now)
	if err != nil {
		return err
	}
	if tag.RowsAffected() != 1 {
		return apperr.Forbidden()
	}
	return nil
}

// LinkVerified joins access only. Both external identities have completed a
// session-bound OAuth challenge before this transaction.
func (s *Store) LinkVerified(ctx context.Context, current, session uuid.UUID, sourceProvider, sourceSubject string, target External, previousToken, nextToken string, now time.Time) (time.Time, error) {
	var expiry time.Time
	err := db.InTx(ctx, s.pool, func(tx db.Tx) error {
		// Independent OAuth flows may join overlapping sets. SQLite already holds
		// the write lock. PostgreSQL serializes the infrequent link operations.
		if tx.Dialect() == db.Postgres {
			if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(704321509)`); err != nil {
				return err
			}
		}
		var person uuid.UUID
		err := tx.QueryRow(ctx, `SELECT w.person_id,s.expires_at FROM sessions s JOIN workspace_directory w ON w.id=s.user_id
   JOIN user_identities i ON i.user_id=w.id JOIN users u ON u.id=w.id
   WHERE s.id=$1 AND s.user_id=$2 AND s.token_hash=$6 AND s.revoked_at IS NULL AND s.expires_at>$3
   AND i.provider=$4 AND i.subject=$5 AND (u.status='active' OR u.disabled_until<=$3)
   AND NOT `+SuspendedSibling("u.id", "$3")+" FOR UPDATE OF s", session, current, now, sourceProvider, sourceSubject, HashToken(previousToken)).Scan(&person, &expiry)
		if db.IsNoRows(err) {
			return apperr.Forbidden()
		}
		if err != nil {
			return err
		}
		// Rotate the proving session atomically with the new access rights.
		if _, err := tx.Exec(ctx, `UPDATE sessions SET token_hash=$2 WHERE id=$1`, session, HashToken(nextToken)); err != nil {
			return err
		}
		var targetPerson uuid.UUID
		err = tx.QueryRow(ctx, `SELECT w.person_id FROM workspace_directory w JOIN user_identities i ON i.user_id=w.id WHERE i.provider=$1 AND i.subject=$2`, target.Provider, target.Subject).Scan(&targetPerson)
		if db.IsNoRows(err) {
			_, err = tx.Exec(ctx, `INSERT INTO user_identities(id,user_id,provider,subject,login,email,email_verified,created_at,last_login_at) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$8)`, uuid.New(), current, target.Provider, target.Subject, nullable(target.Login), nullable(target.Email), target.EmailVerified, now)
			if err != nil {
				return err
			}
		} else {
			if err != nil {
				return err
			}
			if targetPerson == person {
				return nil
			}
			var blocked bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM users u JOIN workspace_directory w ON w.id=u.id WHERE w.person_id=$1 AND u.status='disabled' AND (u.disabled_until IS NULL OR u.disabled_until>$2))`, targetPerson, now).Scan(&blocked); err != nil {
				return err
			}
			if blocked {
				return apperr.Forbidden()
			}
			_, err = tx.Exec(ctx, `INSERT INTO workspace_links(workspace_id,person_id)
    SELECT id,$1 FROM workspace_directory WHERE person_id IN ($1,$2)
    ON CONFLICT(workspace_id) DO UPDATE SET person_id=excluded.person_id`, person, targetPerson)
			if err != nil {
				return err
			}
		}
		_, err = tx.Exec(ctx, `UPDATE sessions SET revoked_at=$3,revoked_reason='identity_linked' WHERE user_id IN `+WorkspaceIDs("$1")+` AND id<>$2 AND revoked_at IS NULL`, current, session, now)
		return err
	})
	return expiry, err
}
