-- +goose Up
ALTER TABLE request_logs ADD COLUMN first_byte_timing JSONB;

-- +goose Down
ALTER TABLE request_logs DROP COLUMN first_byte_timing;
