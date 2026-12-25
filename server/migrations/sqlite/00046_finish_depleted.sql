-- +goose Up
ALTER TABLE plans ADD COLUMN allow_finish_depleted INTEGER NOT NULL DEFAULT 1 CHECK (allow_finish_depleted IN (0,1));
-- +goose Down
ALTER TABLE plans DROP COLUMN allow_finish_depleted;
