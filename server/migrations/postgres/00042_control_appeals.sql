-- +goose Up
ALTER TABLE users ADD COLUMN suspension_id TEXT NOT NULL DEFAULT '';
ALTER TABLE users ADD COLUMN suspension_event TEXT NOT NULL DEFAULT '';
CREATE TABLE control_appeals (
 id UUID PRIMARY KEY,
 user_id UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
 suspension_id TEXT NOT NULL,
 event_id TEXT NOT NULL,
 form TEXT NOT NULL,
 status TEXT NOT NULL,
 report TEXT NOT NULL DEFAULT '',
 created_at TIMESTAMPTZ NOT NULL,
 updated_at TIMESTAMPTZ NOT NULL,
 UNIQUE(user_id,suspension_id)
);
CREATE INDEX control_appeals_queue_idx ON control_appeals(status,created_at);
-- +goose Down
DROP TABLE control_appeals;
ALTER TABLE users DROP COLUMN suspension_event;
ALTER TABLE users DROP COLUMN suspension_id;
