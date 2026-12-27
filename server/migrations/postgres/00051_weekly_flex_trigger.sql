-- +goose Up
ALTER TABLE plans ADD COLUMN weekly_flex_trigger_bps INTEGER NOT NULL DEFAULT 8000
    CHECK (weekly_flex_trigger_bps BETWEEN 1 AND 10000);

-- +goose Down
ALTER TABLE plans DROP COLUMN weekly_flex_trigger_bps;
