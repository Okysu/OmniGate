-- +goose Up
ALTER TABLE plans ADD COLUMN allow_weekly_flex INTEGER NOT NULL DEFAULT 0 CHECK (allow_weekly_flex IN (0,1));
-- Keep the advance on the same row that serializes settlement. Quota resets
-- only touch quota_usage, so they cannot erase a transfer or grant it twice.
ALTER TABLE subscriptions ADD COLUMN flex_activated_at TEXT;
ALTER TABLE subscriptions ADD COLUMN flex_state TEXT;
CREATE INDEX subscriptions_flex_user ON subscriptions(user_id, flex_activated_at DESC) WHERE flex_activated_at IS NOT NULL;

CREATE TABLE channel_balance_samples (
    channel_id TEXT NOT NULL REFERENCES channels(id) ON DELETE CASCADE,
    plugin_version_id TEXT NOT NULL,
    bucket_at TEXT NOT NULL,
    fetched_at TEXT NOT NULL,
    currency TEXT NOT NULL,
    balance_nano INTEGER NOT NULL,
    available INTEGER NOT NULL,
    PRIMARY KEY (channel_id, bucket_at)
);

-- +goose Down
DROP TABLE channel_balance_samples;
DROP INDEX subscriptions_flex_user;
ALTER TABLE subscriptions DROP COLUMN flex_state;
ALTER TABLE subscriptions DROP COLUMN flex_activated_at;
ALTER TABLE plans DROP COLUMN allow_weekly_flex;
