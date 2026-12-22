-- +goose Up
ALTER TABLE control_settings ADD COLUMN moderation_secret TEXT NOT NULL DEFAULT '';
CREATE TABLE control_checks (
 id UUID PRIMARY KEY,
 request_id TEXT NOT NULL,
 config_version INTEGER NOT NULL,
 results TEXT NOT NULL,
 created_at TIMESTAMPTZ NOT NULL
);
CREATE INDEX control_checks_time ON control_checks(created_at DESC, id DESC);
-- +goose Down
DROP TABLE control_checks;
ALTER TABLE control_settings DROP COLUMN moderation_secret;
