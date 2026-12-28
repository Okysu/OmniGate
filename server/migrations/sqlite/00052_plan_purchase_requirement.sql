-- +goose Up
ALTER TABLE plans ADD COLUMN purchase_requirement TEXT NOT NULL DEFAULT '{}'
    CHECK (json_type(purchase_requirement) = 'object');
ALTER TABLE subscriptions ADD COLUMN quota_level INTEGER CHECK (quota_level >= 0);

-- +goose Down
ALTER TABLE subscriptions DROP COLUMN quota_level;
ALTER TABLE plans DROP COLUMN purchase_requirement;
