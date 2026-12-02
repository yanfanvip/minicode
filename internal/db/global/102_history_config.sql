-- +goose Up
-- History carry settings: controls cross-session/cross-turn history disclosure
-- (task summary injection, open-items injection, fallback history) and the
-- task-summary relevance threshold.

CREATE TABLE IF NOT EXISTS history_config (
    id                      INTEGER PRIMARY KEY CHECK (id = 1),
    carry_history           INTEGER NOT NULL DEFAULT 1,
    task_summary_threshold  REAL NOT NULL DEFAULT 0.25,
    time_updated            INTEGER NOT NULL
);

-- +goose Down
DROP TABLE IF EXISTS history_config;
