-- +goose Up
ALTER TABLE user_groups ADD COLUMN monthly_credit_nano INTEGER NOT NULL DEFAULT 0 CHECK (monthly_credit_nano >= 0);

CREATE TABLE group_monthly_grants (
    group_id TEXT NOT NULL REFERENCES user_groups(id) ON DELETE CASCADE,
    user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    grant_month text NOT NULL,
    ledger_id TEXT NOT NULL REFERENCES ledger_entries(id),
    PRIMARY KEY (group_id, user_id, grant_month)
);

-- +goose Down
DROP TABLE group_monthly_grants;
ALTER TABLE user_groups DROP COLUMN monthly_credit_nano;
