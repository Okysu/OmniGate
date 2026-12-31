-- +goose Up
-- Usage of requests whose detailed logs were removed by log retention. It is
-- added in the transaction that deletes the logs, so these tables plus
-- request_logs are always the complete history, with nothing counted twice.
CREATE TABLE usage_daily (
    day                TEXT NOT NULL,  -- UTC, YYYY-MM-DD
    user_id            UUID NOT NULL,  -- all zeros: not known
    key_id             UUID NOT NULL,
    channel_id         UUID NOT NULL,
    model              TEXT NOT NULL,
    client             TEXT NOT NULL,
    requests           BIGINT NOT NULL,
    errors             BIGINT NOT NULL,
    rejected           BIGINT NOT NULL,
    input_tokens       BIGINT NOT NULL,
    output_tokens      BIGINT NOT NULL,
    cache_read_tokens  BIGINT NOT NULL,
    cache_write_tokens BIGINT NOT NULL,
    reasoning_tokens   BIGINT NOT NULL,
    images             BIGINT NOT NULL,
    cost_nano          BIGINT NOT NULL,
    charge_nano        BIGINT NOT NULL,
    quota_charge_nano  BIGINT NOT NULL,
    PRIMARY KEY (user_id, day, key_id, model, channel_id, client)
);
CREATE INDEX usage_daily_day ON usage_daily (day);
-- When each person was active: successful requests per UTC hour.
CREATE TABLE usage_hours (
    user_id  UUID NOT NULL,
    day      TEXT NOT NULL,
    hour     BIGINT NOT NULL,
    requests BIGINT NOT NULL,
    tokens   BIGINT NOT NULL,
    PRIMARY KEY (user_id, day, hour)
);

-- +goose Down
DROP TABLE usage_hours;
DROP TABLE usage_daily;
