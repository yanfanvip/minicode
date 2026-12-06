-- +goose Up
-- Per-turn task run markers. One row per agent loop run (one turn of work).
-- The agent must end every run by calling task_summary(action=finish), which
-- marks the row done. A run that ends without the marker (the model emitted an
-- early stop token mid-task, the process died, the user aborted) is left
-- non-done; the next run detects it and resumes the work via an LLM summary of
-- the interrupted run's message range (skipped when the run is older than the
-- resume window).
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
