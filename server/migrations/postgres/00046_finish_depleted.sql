-- +goose Up
ALTER TABLE plans ADD COLUMN allow_finish_depleted BOOLEAN NOT NULL DEFAULT TRUE;
-- +goose Down
ALTER TABLE plans DROP COLUMN allow_finish_depleted;
