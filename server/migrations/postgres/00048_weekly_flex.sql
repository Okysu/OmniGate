-- +goose Up
ALTER TABLE plans ADD COLUMN allow_weekly_flex BOOLEAN NOT NULL DEFAULT FALSE;
-- Keep the advance on the same row that serializes settlement. Quota resets
-- only touch quota_usage, so they cannot erase a transfer or grant it twice.
ALTER TABLE subscriptions ADD COLUMN flex_activated_at TIMESTAMPTZ;
ALTER TABLE subscriptions ADD COLUMN flex_state TEXT;
CREATE INDEX subscriptions_flex_user ON subscriptions(user_id, flex_activated_at DESC) WHERE flex_activated_at IS NOT NULL;

CREATE TABLE channel_balance_samples (
    channel_id UUID NOT NULL REFERENCES channels(id) ON DELETE CASCADE,
    plugin_version_id UUID NOT NULL,
    bucket_at TIMESTAMPTZ NOT NULL,
    fetched_at TIMESTAMPTZ NOT NULL,
    currency TEXT NOT NULL,
    balance_nano BIGINT NOT NULL,
    available BOOLEAN NOT NULL,
    PRIMARY KEY (channel_id, bucket_at)
);

-- +goose Down
DROP TABLE channel_balance_samples;
DROP INDEX subscriptions_flex_user;
ALTER TABLE subscriptions DROP COLUMN flex_state;
ALTER TABLE subscriptions DROP COLUMN flex_activated_at;
ALTER TABLE plans DROP COLUMN allow_weekly_flex;
