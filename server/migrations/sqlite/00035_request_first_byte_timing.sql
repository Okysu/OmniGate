-- +goose Up
ALTER TABLE request_logs ADD COLUMN first_byte_timing TEXT CHECK(first_byte_timing IS NULL OR json_valid(first_byte_timing));

-- +goose Down
ALTER TABLE request_logs DROP COLUMN first_byte_timing;
