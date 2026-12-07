-- +goose Up
CREATE TABLE group_additional_reviewers (
    group_id TEXT NOT NULL REFERENCES group_enrollment(group_id) ON DELETE CASCADE,
    user_id TEXT NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    PRIMARY KEY (group_id, user_id)
);
CREATE INDEX group_additional_reviewers_user_idx ON group_additional_reviewers(user_id, group_id);

-- +goose Down
DROP TABLE group_additional_reviewers;
