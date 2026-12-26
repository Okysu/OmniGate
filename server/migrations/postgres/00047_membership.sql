-- +goose Up
CREATE TABLE membership_config (
 id INTEGER PRIMARY KEY, version INTEGER NOT NULL, settings TEXT NOT NULL
);
INSERT INTO membership_config VALUES(1,0,'{}');
CREATE TABLE membership_batches (
 batch_id UUID PRIMARY KEY REFERENCES redeem_batches(id), amount_nano BIGINT NOT NULL CHECK(amount_nano>0)
);
CREATE TABLE membership_entries (
 id UUID PRIMARY KEY, user_id UUID NOT NULL REFERENCES users(id), source TEXT NOT NULL,
 amount_nano BIGINT NOT NULL, created_at TIMESTAMPTZ NOT NULL,
 reversal_of UUID UNIQUE
);
CREATE INDEX membership_entries_user ON membership_entries(user_id,created_at);
CREATE TABLE membership_draws (
 user_id UUID NOT NULL REFERENCES users(id), month_key INTEGER NOT NULL, chances INTEGER NOT NULL,
 PRIMARY KEY(user_id,month_key)
);
CREATE TABLE purchase_segments (
 purchase_id UUID PRIMARY KEY REFERENCES plan_purchases(id), subscription_id UUID NOT NULL REFERENCES subscriptions(id) ON DELETE CASCADE,
 starts_at TIMESTAMPTZ NOT NULL, ends_at TIMESTAMPTZ NOT NULL,
 basis_nano BIGINT NOT NULL CHECK(basis_nano > 0)
);
CREATE INDEX plan_purchases_sub_history ON plan_purchases(subscription_id,created_at,id);
CREATE INDEX purchase_segments_sub ON purchase_segments(subscription_id);
-- +goose Down
DROP INDEX plan_purchases_sub_history;
DROP TABLE purchase_segments;
DROP TABLE membership_draws;
DROP TABLE membership_entries;
DROP TABLE membership_batches;
DROP TABLE membership_config;
