-- +goose Up
CREATE TABLE IF NOT EXISTS compaction_event (
    id TEXT PRIMARY KEY,
    session_id TEXT NOT NULL,
    reason TEXT NOT NULL DEFAULT '',
    tokens_before INTEGER NOT NULL DEFAULT 0,
    tokens_after INTEGER NOT NULL DEFAULT 0,
    messages_before INTEGER NOT NULL DEFAULT 0,
    messages_after INTEGER NOT NULL DEFAULT 0,
    time_created INTEGER NOT NULL,
    FOREIGN KEY (session_id) REFERENCES session(id) ON DELETE CASCADE
);

CREATE INDEX IF NOT EXISTS idx_compaction_event_session ON compaction_event(session_id);
CREATE INDEX IF NOT EXISTS idx_compaction_event_time ON compaction_event(time_created);

-- +goose Down
DROP TABLE IF EXISTS compaction_event;
