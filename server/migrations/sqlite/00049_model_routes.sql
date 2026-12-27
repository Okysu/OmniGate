-- +goose Up
CREATE TABLE model_routes (
    scope_id TEXT PRIMARY KEY,
    user_id TEXT UNIQUE REFERENCES users(id) ON DELETE CASCADE,
    version INTEGER NOT NULL CHECK (version > 0),
    routes TEXT NOT NULL,
    CHECK ((user_id IS NULL AND scope_id = 'platform') OR
           (user_id IS NOT NULL AND scope_id = CAST(user_id AS TEXT)))
);
-- +goose Down
DROP TABLE model_routes;
