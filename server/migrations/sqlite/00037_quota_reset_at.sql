-- +goose Up
ALTER TABLE quota_usage ADD COLUMN reset_at TEXT;
CREATE INDEX quota_usage_reset_at_idx ON quota_usage (subscription_id, rule_id, reset_at)
    WHERE reset_at IS NOT NULL;

-- +goose Down
DROP INDEX quota_usage_reset_at_idx;
ALTER TABLE quota_usage DROP COLUMN reset_at;
