-- +goose Up
CREATE TABLE IF NOT EXISTS mcp_config (
    directory   TEXT PRIMARY KEY,
    enabled     INTEGER NOT NULL DEFAULT 0,
    command     TEXT NOT NULL DEFAULT 'ogden',
    args        TEXT NOT NULL DEFAULT 'mcp',
    extra_env   TEXT NOT NULL DEFAULT '',
    time_updated INTEGER NOT NULL
);

-- +goose Down
DROP TABLE IF EXISTS mcp_config;
