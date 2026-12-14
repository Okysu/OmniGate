-- +goose Up
CREATE TABLE channel_hosting (
    channel_id TEXT PRIMARY KEY REFERENCES channels(id) ON DELETE CASCADE,
    user_id TEXT NOT NULL,
    prefix TEXT NOT NULL,
    share_bps INTEGER NOT NULL CHECK (share_bps BETWEEN 0 AND 10000),
    version TEXT NOT NULL,
    public_models TEXT NOT NULL DEFAULT '[]',
    FOREIGN KEY (channel_id, user_id) REFERENCES channel_shares(channel_id, user_id) ON DELETE CASCADE
);

CREATE UNIQUE INDEX ledger_entries_hosting_request_idx ON ledger_entries (ref_id)
    WHERE ref_type = 'request' AND kind = 'adjust';

-- +goose Down
DROP INDEX ledger_entries_hosting_request_idx;
DROP TABLE channel_hosting;
