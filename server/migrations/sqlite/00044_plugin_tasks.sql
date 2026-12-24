-- +goose Up
-- Owners of asynchronous upstream tasks created through plugin routes
-- (docs/contracts/plugin-routes.md §7). Keys and channels may be deleted
-- while a task exists, so they are not foreign keys.
CREATE TABLE plugin_tasks (
 id TEXT PRIMARY KEY,
 user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
 key_id TEXT NOT NULL,
 channel_id TEXT NOT NULL,
 kind TEXT NOT NULL,
 external_id TEXT NOT NULL,
 model TEXT NOT NULL,
 created_at TEXT NOT NULL,
 expires_at TEXT NOT NULL,
 UNIQUE(user_id,kind,external_id)
);
CREATE INDEX plugin_tasks_expires_idx ON plugin_tasks(expires_at);
-- +goose Down
DROP TABLE plugin_tasks;
