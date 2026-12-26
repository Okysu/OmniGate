-- +goose Up
CREATE TABLE membership_config (
 id INTEGER PRIMARY KEY, version INTEGER NOT NULL, settings TEXT NOT NULL
);
INSERT INTO membership_config VALUES(1,0,'{}');
CREATE TABLE membership_batches (
 batch_id TEXT PRIMARY KEY REFERENCES redeem_batches(id), amount_nano INTEGER NOT NULL CHECK(amount_nano>0)
);
CREATE TABLE membership_entries (
 id TEXT PRIMARY KEY, user_id TEXT NOT NULL REFERENCES users(id), source TEXT NOT NULL,
 amount_nano INTEGER NOT NULL, created_at TEXT NOT NULL,
 reversal_of TEXT UNIQUE
);
CREATE INDEX membership_entries_user ON membership_entries(user_id,created_at);
CREATE TABLE membership_draws (
 user_id TEXT NOT NULL REFERENCES users(id), month_key INTEGER NOT NULL, chances INTEGER NOT NULL,
 PRIMARY KEY(user_id,month_key)
);
CREATE TABLE purchase_segments (
 purchase_id TEXT PRIMARY KEY REFERENCES plan_purchases(id), subscription_id TEXT NOT NULL REFERENCES subscriptions(id) ON DELETE CASCADE,
 starts_at TEXT NOT NULL, ends_at TEXT NOT NULL,
 basis_nano INTEGER NOT NULL CHECK(basis_nano > 0)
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
