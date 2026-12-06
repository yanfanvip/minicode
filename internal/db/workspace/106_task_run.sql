-- +goose Up
-- Per-turn task run markers. One row per agent loop run (one turn of work),
-- created when the run starts and closed when the loop exits — no completion
-- marker is required. The row count tells a conversation's first turn apart
-- from later ones: the first turn summarizes the previous session in the same
-- directory (3-day window) into L1 so a new conversation picks up the thread.
CREATE TABLE IF NOT EXISTS task_run (
    id               TEXT PRIMARY KEY,
    session_id       TEXT NOT NULL REFERENCES session(id) ON DELETE CASCADE,
    start_message_id TEXT NOT NULL DEFAULT '',
    end_message_id   TEXT NOT NULL DEFAULT '',
    status           TEXT NOT NULL DEFAULT 'running',
    summary          TEXT NOT NULL DEFAULT '',
    time_created     INTEGER NOT NULL,
    time_updated     INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_task_run_session ON task_run(session_id, time_updated);
CREATE INDEX IF NOT EXISTS idx_task_run_status ON task_run(status, time_updated);

-- +goose Down
DROP TABLE IF EXISTS task_run;
