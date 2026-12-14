-- +goose Up
ALTER TABLE reservations ADD COLUMN model TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE reservations DROP COLUMN model;
