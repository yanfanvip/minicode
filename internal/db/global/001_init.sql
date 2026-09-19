-- +goose Up
-- Global config database (config.db) — user-level preferences shared across projects.
-- This file is a single consolidated initialization script replacing the former
-- 58-file goose migration set that was shared with the workspace database.

CREATE TABLE IF NOT EXISTS model_preference (
    id                  TEXT PRIMARY KEY,
    enabled             INTEGER NOT NULL DEFAULT 1,
    provider_id         TEXT NOT NULL,
    display_name        TEXT NOT NULL DEFAULT '',
    is_custom           INTEGER NOT NULL DEFAULT 0,
    request_params      TEXT NOT NULL DEFAULT '',
    context_window_tokens INTEGER NOT NULL DEFAULT 0,
    time_created        INTEGER NOT NULL,
    time_updated        INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_model_preference_provider ON model_preference(provider_id);

CREATE TABLE IF NOT EXISTS model_capability (
    model_id                TEXT PRIMARY KEY,
    supports_images         INTEGER NOT NULL DEFAULT 0,
    probed_at               INTEGER NOT NULL,
    context_window_tokens   INTEGER NOT NULL DEFAULT 0,
    context_window_source   TEXT NOT NULL DEFAULT '',
    context_window_probed_at INTEGER NOT NULL DEFAULT 0
);

CREATE TABLE IF NOT EXISTS provider_config (
    provider_id     TEXT PRIMARY KEY,
    api_key         TEXT NOT NULL DEFAULT '',
    base_url        TEXT NOT NULL DEFAULT '',
    display_name    TEXT NOT NULL DEFAULT '',
    provider_type   TEXT NOT NULL DEFAULT 'openai_compat',
    time_updated    INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS memory_config (
    id              INTEGER PRIMARY KEY CHECK (id = 1),
    enabled         INTEGER NOT NULL DEFAULT 0,
    embed_provider_id TEXT NOT NULL DEFAULT '',
    embed_model     TEXT NOT NULL DEFAULT '',
    embed_api_key   TEXT NOT NULL DEFAULT '',
    embed_base_url  TEXT NOT NULL DEFAULT '',
    chat_provider_id TEXT NOT NULL DEFAULT '',
    chat_model      TEXT NOT NULL DEFAULT '',
    chat_api_key    TEXT NOT NULL DEFAULT '',
    chat_base_url   TEXT NOT NULL DEFAULT '',
    time_updated    INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS search_config (
    id              INTEGER PRIMARY KEY CHECK (id = 1),
    enabled         INTEGER NOT NULL DEFAULT 0,
    use_real_profile INTEGER NOT NULL DEFAULT 0,
    time_updated    INTEGER NOT NULL
);

-- +goose Down
DROP TABLE IF EXISTS search_config;
DROP TABLE IF EXISTS memory_config;
DROP TABLE IF EXISTS provider_config;
DROP TABLE IF EXISTS model_capability;
DROP TABLE IF EXISTS model_preference;