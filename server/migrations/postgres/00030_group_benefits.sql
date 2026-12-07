-- +goose Up
CREATE TABLE group_enrollment (
    group_id uuid PRIMARY KEY REFERENCES user_groups(id) ON DELETE CASCADE,
    reviewer_id uuid REFERENCES users(id) ON DELETE SET NULL,
    enabled boolean NOT NULL DEFAULT false,
    fields jsonb NOT NULL,
    version integer NOT NULL DEFAULT 1
);
CREATE TABLE group_applications (
    group_id uuid NOT NULL REFERENCES user_groups(id) ON DELETE CASCADE,
    user_id uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    submission_id uuid NOT NULL,
    answers jsonb NOT NULL,
    fields jsonb NOT NULL,
    status text NOT NULL CHECK (status IN ('pending','approved','rejected','revoked')),
    valid_until timestamptz,
    updated_at timestamptz NOT NULL,
    PRIMARY KEY (group_id,user_id)
);
CREATE TABLE group_verified_fields (
    group_id uuid NOT NULL,
    user_id uuid NOT NULL,
    field_key text NOT NULL,
    value text NOT NULL,
    PRIMARY KEY(group_id,field_key,value),
    UNIQUE(group_id,user_id,field_key),
    FOREIGN KEY(group_id,user_id) REFERENCES group_applications(group_id,user_id) ON DELETE CASCADE
);
CREATE TABLE group_plans (
    group_id uuid NOT NULL REFERENCES user_groups(id) ON DELETE CASCADE,
    plan_id uuid NOT NULL REFERENCES plans(id),
    PRIMARY KEY (group_id,plan_id)
);
-- Retain the origin even after the group is deleted, for history and isolation from paid grants.
ALTER TABLE subscriptions ADD COLUMN benefit_group_id uuid;
CREATE UNIQUE INDEX group_sub_owner_idx ON subscriptions(benefit_group_id,user_id,plan_id) WHERE benefit_group_id IS NOT NULL;

-- Retain the snapshot used to admit requests that settle after renewal.
CREATE TABLE group_subscription_cycles (
    subscription_id uuid NOT NULL REFERENCES subscriptions(id) ON DELETE CASCADE,
    starts_at timestamptz NOT NULL,
    ends_at timestamptz NOT NULL,
    rules jsonb NOT NULL,
    PRIMARY KEY(subscription_id,starts_at)
);

-- +goose Down
DROP TABLE group_subscription_cycles;
-- Existing individual subscriptions finish their current term after rollback.
DROP INDEX group_sub_owner_idx;
ALTER TABLE subscriptions DROP COLUMN benefit_group_id;
DROP TABLE group_plans;
DROP TABLE group_verified_fields;
DROP TABLE group_applications;
DROP TABLE group_enrollment;
