package gateway

import (
	"context"
	"time"

	"github.com/google/uuid"

	"omnigate/internal/platform/db"
)

const (
	maxTaskID     = 256
	taskRetention = 30 * 24 * time.Hour
)

// Task records which channel created an asynchronous upstream task and for
// whom (docs/contracts/plugin-routes.md §7).
type Task struct {
	ID, UserID, KeyID, ChannelID uuid.UUID
	Kind, ExternalID, Model      string
	CreatedAt, ExpiresAt         time.Time
}

// TaskStore stores plugin tasks.
type TaskStore struct{ pool *db.DB }

func NewTaskStore(pool *db.DB) *TaskStore { return &TaskStore{pool: pool} }

// Save records t. A task id the user already has moves to the newer channel;
// moved reports that case.
func (s *TaskStore) Save(ctx context.Context, t Task) (moved bool, err error) {
	err = db.InTx(ctx, s.pool, func(tx db.Tx) error {
		moved = false
		var old uuid.UUID
		err := tx.QueryRow(ctx, `SELECT channel_id FROM plugin_tasks WHERE user_id = $1 AND kind = $2 AND external_id = $3`, t.UserID, t.Kind, t.ExternalID).Scan(&old)
		if err != nil && !db.IsNoRows(err) {
			return err
		}
		moved = err == nil && old != t.ChannelID
		_, err = tx.Exec(ctx, `INSERT INTO plugin_tasks (id, user_id, key_id, channel_id, kind, external_id, model, created_at, expires_at)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)
			ON CONFLICT (user_id, kind, external_id) DO UPDATE SET key_id = excluded.key_id, channel_id = excluded.channel_id,
			model = excluded.model, created_at = excluded.created_at, expires_at = excluded.expires_at`,
			t.ID, t.UserID, t.KeyID, t.ChannelID, t.Kind, t.ExternalID, t.Model, t.CreatedAt.UTC(), t.ExpiresAt.UTC())
		return err
	})
	return moved, err
}

// Find returns a user's unexpired task (nil = none).
func (s *TaskStore) Find(ctx context.Context, userID uuid.UUID, kind, externalID string, now time.Time) (*Task, error) {
	t := Task{UserID: userID, Kind: kind, ExternalID: externalID}
	err := s.pool.QueryRow(ctx, `SELECT id, key_id, channel_id, model, created_at, expires_at FROM plugin_tasks
		WHERE user_id = $1 AND kind = $2 AND external_id = $3 AND expires_at > $4`, userID, kind, externalID, now.UTC()).
		Scan(&t.ID, &t.KeyID, &t.ChannelID, &t.Model, &t.CreatedAt, &t.ExpiresAt)
	if db.IsNoRows(err) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &t, nil
}

// Prune deletes expired tasks.
func (s *TaskStore) Prune(ctx context.Context, now time.Time) error {
	_, err := s.pool.Exec(ctx, `DELETE FROM plugin_tasks WHERE expires_at <= $1`, now.UTC())
	return err
}
