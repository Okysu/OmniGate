-- +goose Up
-- PostgreSQL already uses its native boolean type. Keep dialect versions aligned.
SELECT 1;

-- +goose Down
SELECT 1;
