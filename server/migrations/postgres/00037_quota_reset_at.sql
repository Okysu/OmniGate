-- +goose Up
-- A one-off override belongs to the usage window, never the plan or its renewal.
ALTER TABLE quota_usage ADD COLUMN reset_at timestamptz;
CREATE INDEX quota_usage_reset_at_idx ON quota_usage (subscription_id, rule_id, reset_at)
    WHERE reset_at IS NOT NULL;

-- +goose Down
DROP INDEX quota_usage_reset_at_idx;
ALTER TABLE quota_usage DROP COLUMN reset_at;
