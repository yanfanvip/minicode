-- +goose Up
-- Session-scoped findings recorded by the agent during execution: problems
-- discovered (issue), unfinished tasks (todo) and key facts (info). Persisted
-- so open items can be injected into L1 context for the next turn or a new
-- session to pick up, and queried on demand via the task_summary tool.
CREATE TABLE IF NOT EXISTS session_item (
    id           TEXT PRIMARY KEY,
    session_id   TEXT NOT NULL REFERENCES session(id) ON DELETE CASCADE,
    kind         TEXT NOT NULL DEFAULT 'todo',
    content      TEXT NOT NULL,
    status       TEXT NOT NULL DEFAULT 'open',
    time_created INTEGER NOT NULL,
    time_updated INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_session_item_session ON session_item(session_id);
CREATE INDEX IF NOT EXISTS idx_session_item_status ON session_item(status, time_updated);

-- +goose Down
DROP TABLE IF EXISTS session_item;
