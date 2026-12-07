-- +goose Up
ALTER TABLE group_enrollment RENAME COLUMN enabled TO previous_enabled;
ALTER TABLE group_enrollment ADD COLUMN enabled INTEGER NOT NULL DEFAULT 0 CHECK (enabled IN (0, 1));
UPDATE group_enrollment SET enabled = previous_enabled;
ALTER TABLE group_enrollment DROP COLUMN previous_enabled;

-- +goose Down
ALTER TABLE group_enrollment RENAME COLUMN enabled TO previous_enabled;
ALTER TABLE group_enrollment ADD COLUMN enabled BOOLEAN NOT NULL DEFAULT false;
UPDATE group_enrollment SET enabled = previous_enabled;
ALTER TABLE group_enrollment DROP COLUMN previous_enabled;
