-- +goose Up
CREATE TABLE workspace_links (
    workspace_id uuid PRIMARY KEY REFERENCES users(id) ON DELETE CASCADE,
    person_id uuid NOT NULL,
    label TEXT NOT NULL DEFAULT ''
);
CREATE INDEX workspace_links_person ON workspace_links(person_id);
CREATE VIEW workspace_directory AS
    SELECT u.id, COALESCE(l.person_id, u.id) AS person_id,
           COALESCE(NULLIF(l.label,''),u.display_name) AS name, u.group_id, u.role
    FROM users u LEFT JOIN workspace_links l ON l.workspace_id=u.id;

CREATE VIEW workspace_group_recipients AS
    SELECT w.id FROM workspace_directory w
    WHERE NOT EXISTS (SELECT 1 FROM workspace_links mine JOIN workspace_links other ON mine.person_id=other.person_id
        JOIN users sibling ON sibling.id=other.workspace_id
        WHERE mine.workspace_id=w.id AND sibling.group_id=w.group_id AND sibling.id<w.id);

CREATE TABLE workspace_query_keys (
    id uuid PRIMARY KEY,
    issuer_id uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    name TEXT NOT NULL,
    token_hash TEXT NOT NULL UNIQUE,
    created_at timestamptz NOT NULL
);
CREATE INDEX workspace_query_keys_issuer ON workspace_query_keys(issuer_id);
CREATE TABLE workspace_query_grants (
    key_id uuid NOT NULL REFERENCES workspace_query_keys(id) ON DELETE CASCADE,
    workspace_id uuid NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    PRIMARY KEY(key_id,workspace_id)
);

-- +goose Down
DROP TABLE workspace_query_grants;
DROP TABLE workspace_query_keys;
DROP VIEW workspace_group_recipients;
DROP VIEW workspace_directory;
DROP TABLE workspace_links;
