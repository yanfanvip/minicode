-- +goose Up
-- Summarizer model selection: which configured model handles background
-- summarization work (context compaction summaries, fallback history
-- summaries, long-reasoning summaries). Empty model_id means automatic
-- (heuristic) selection based on the session model.

CREATE TABLE IF NOT EXISTS summarizer_config (
    id           INTEGER PRIMARY KEY CHECK (id = 1),
    model_id     TEXT NOT NULL DEFAULT '',
    time_updated INTEGER NOT NULL
);

-- +goose Down
DROP TABLE IF EXISTS summarizer_config;
