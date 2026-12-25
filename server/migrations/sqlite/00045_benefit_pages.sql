-- +goose Up
CREATE TABLE benefit_pages (
 slug TEXT PRIMARY KEY,
 version INTEGER NOT NULL,
 live_version INTEGER NOT NULL DEFAULT 0
);
CREATE TABLE benefit_page_versions (
 slug TEXT NOT NULL REFERENCES benefit_pages(slug) ON DELETE CASCADE,
 version INTEGER NOT NULL,
 body TEXT NOT NULL,
 author TEXT NOT NULL,
 saved_at TEXT NOT NULL,
 PRIMARY KEY (slug, version)
);
-- +goose Down
DROP TABLE benefit_page_versions;
DROP TABLE benefit_pages;
