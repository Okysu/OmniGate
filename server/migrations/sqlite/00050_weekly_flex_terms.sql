-- +goose Up
-- One basis point is 0.01%. Leave a positive allowance in the following window.
ALTER TABLE plans ADD COLUMN weekly_flex_bps INTEGER NOT NULL DEFAULT 2000
    CHECK (weekly_flex_bps BETWEEN 1 AND 9999);
ALTER TABLE plans ADD COLUMN weekly_flex_cooldown_days INTEGER NOT NULL DEFAULT 30
    CHECK (weekly_flex_cooldown_days BETWEEN 1 AND 366);

-- +goose Down
ALTER TABLE plans DROP COLUMN weekly_flex_cooldown_days;
ALTER TABLE plans DROP COLUMN weekly_flex_bps;
