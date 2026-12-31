-- +goose Up
-- Pictures generated for activity pages.
CREATE TABLE benefit_images (
    id         UUID PRIMARY KEY,
    mime       TEXT NOT NULL,
    data       BYTEA NOT NULL,
    model      TEXT NOT NULL,
    prompt     TEXT NOT NULL,
    created_by UUID NOT NULL,
    created_at TIMESTAMPTZ NOT NULL
);
-- Annual report lines written by a model, once per person and page.
CREATE TABLE benefit_report_words (
    slug     TEXT NOT NULL,
    user_id  UUID NOT NULL REFERENCES users(id) ON DELETE CASCADE,
    attempts INTEGER NOT NULL,
    body     TEXT NOT NULL,
    PRIMARY KEY (slug, user_id)
);

-- +goose Down
DROP TABLE benefit_report_words;
DROP TABLE benefit_images;
