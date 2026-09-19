-- +goose Up
-- DEPRECATED: These tables have been migrated to workspace databases (minicode.db).
-- callgraph_config: now accessed via ws.DB in callgraph_routes.go
-- theme: now accessed via ws.DB in theme_routes.go
-- callgraph_agent_config: feature removed, always returns enabled=true
-- mcp_config: replaced by JSON file-based config (mcp.json)

DROP TABLE IF EXISTS callgraph_config;
DROP TABLE IF EXISTS theme;
DROP TABLE IF EXISTS callgraph_agent_config;
DROP TABLE IF EXISTS mcp_config;

-- +goose Down
-- Recreate tables for rollback (empty data, schema only)

CREATE TABLE IF NOT EXISTS callgraph_config (
    directory TEXT PRIMARY KEY,
    model     TEXT NOT NULL DEFAULT ''
);

CREATE TABLE IF NOT EXISTS theme (
    directory TEXT PRIMARY KEY,
    primary_color TEXT NOT NULL,
    accent TEXT NOT NULL,
    accent_hover TEXT NOT NULL,
    accent_soft TEXT NOT NULL,
    accent_ring TEXT NOT NULL,
    on_primary TEXT NOT NULL,
    glow TEXT NOT NULL,
    tint TEXT NOT NULL DEFAULT 'rgba(59, 130, 246, 0.05)',
    updated_at INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS callgraph_agent_config (
    id      INTEGER PRIMARY KEY CHECK (id = 1),
    enabled INTEGER NOT NULL DEFAULT 1
);

CREATE TABLE IF NOT EXISTS mcp_config (
    directory   TEXT PRIMARY KEY,
    enabled     INTEGER NOT NULL DEFAULT 0,
    command     TEXT NOT NULL DEFAULT 'ogden',
    args        TEXT NOT NULL DEFAULT 'mcp',
    extra_env   TEXT NOT NULL DEFAULT '',
    time_updated INTEGER NOT NULL
);