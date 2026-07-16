-- +goose Up
CREATE TABLE IF NOT EXISTS session_prompt_queue (
    id TEXT PRIMARY KEY,
    session_id TEXT NOT NULL REFERENCES session(id) ON DELETE CASCADE,
    content TEXT NOT NULL,
    agent TEXT NOT NULL DEFAULT 'build',
    model TEXT NOT NULL DEFAULT '',
    reasoning_mode TEXT NOT NULL DEFAULT '',
    viewport_width INTEGER NOT NULL DEFAULT 0,
    viewport_height INTEGER NOT NULL DEFAULT 0,
    position INTEGER NOT NULL,
    time_created INTEGER NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_session_prompt_queue_session_pos
    ON session_prompt_queue(session_id, position);

-- +goose Down
DROP TABLE IF EXISTS session_prompt_queue;
