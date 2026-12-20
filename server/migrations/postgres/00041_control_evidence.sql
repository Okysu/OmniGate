-- +goose Up
ALTER TABLE control_snapshots ADD COLUMN body_hash TEXT NOT NULL DEFAULT '';
CREATE INDEX control_snapshots_content_idx ON control_snapshots(user_id, body_hash, created_at);
ALTER TABLE control_events ADD COLUMN evidence_meta TEXT NOT NULL DEFAULT '';
ALTER TABLE control_events ADD COLUMN review_input TEXT NOT NULL DEFAULT '';
ALTER TABLE control_events ADD COLUMN response_excerpt TEXT NOT NULL DEFAULT '';
-- +goose Down
ALTER TABLE control_events DROP COLUMN response_excerpt;
ALTER TABLE control_events DROP COLUMN review_input;
ALTER TABLE control_events DROP COLUMN evidence_meta;
DROP INDEX control_snapshots_content_idx;
ALTER TABLE control_snapshots DROP COLUMN body_hash;
