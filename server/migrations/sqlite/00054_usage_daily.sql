-- +goose Up
-- Usage of requests whose detailed logs were removed by log retention. It is
-- added in the transaction that deletes the logs, so these tables plus
-- request_logs are always the complete history, with nothing counted twice.
CREATE TABLE usage_daily (
    day                TEXT NOT NULL,  -- UTC, YYYY-MM-DD
    user_id            TEXT NOT NULL,  -- all zeros: not known
    key_id             TEXT NOT NULL,
    channel_id         TEXT NOT NULL,
    model              TEXT NOT NULL,
    client             TEXT NOT NULL,
    requests           INTEGER NOT NULL,
    errors             INTEGER NOT NULL,
    rejected           INTEGER NOT NULL,
    input_tokens       INTEGER NOT NULL,
    output_tokens      INTEGER NOT NULL,
    cache_read_tokens  INTEGER NOT NULL,
    cache_write_tokens INTEGER NOT NULL,
    reasoning_tokens   INTEGER NOT NULL,
    images             INTEGER NOT NULL,
    cost_nano          INTEGER NOT NULL,
    charge_nano        INTEGER NOT NULL,
    quota_charge_nano  INTEGER NOT NULL,
    PRIMARY KEY (user_id, day, key_id, model, channel_id, client)
) STRICT;
CREATE INDEX usage_daily_day ON usage_daily (day);
-- When each person was active: successful requests per UTC hour.
CREATE TABLE usage_hours (
    user_id  TEXT NOT NULL,
    day      TEXT NOT NULL,
    hour     INTEGER NOT NULL,
    requests INTEGER NOT NULL,
    tokens   INTEGER NOT NULL,
    PRIMARY KEY (user_id, day, hour)
) STRICT;

-- +goose Down
DROP TABLE usage_hours;
DROP TABLE usage_daily;
