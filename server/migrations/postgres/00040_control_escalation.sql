-- +goose Up
ALTER TABLE control_events ADD COLUMN escalation_stage TEXT NOT NULL DEFAULT '';
ALTER TABLE control_events ADD COLUMN escalation TEXT NOT NULL DEFAULT '';
CREATE INDEX control_events_user_rule_idx ON control_events(user_id, rule_id, created_at);
-- +goose Down
DROP INDEX control_events_user_rule_idx;
ALTER TABLE control_events DROP COLUMN escalation;
ALTER TABLE control_events DROP COLUMN escalation_stage;
