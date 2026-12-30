-- +goose Up
-- Workspace database (minicode.db) — per-project session/doc/memory data.
-- This file is a single consolidated initialization script replacing the former
-- 58-file goose migration set that was shared with the global config database.
-- Tables that were only used by the global config.db (model_preference, model_capability,
-- provider_config, memory_config, search_config) are NOT included here.
-- Deprecated tables (theme, mcp_config) are removed.

---------------------------------------------------------------------------
-- Core: sessions, messages, parts, permissions
---------------------------------------------------------------------------

CREATE TABLE IF NOT EXISTS session (
    id              TEXT PRIMARY KEY,
    project_id      TEXT NOT NULL,
    directory       TEXT NOT NULL,
    title           TEXT NOT NULL DEFAULT '',
    permission      TEXT,
    model           TEXT NOT NULL DEFAULT '',
    session_type    TEXT NOT NULL DEFAULT 'build',
    compaction_summary TEXT NOT NULL DEFAULT '',
    memory_tokens_saved INTEGER NOT NULL DEFAULT 0,
    task_summary    TEXT NOT NULL DEFAULT '',
    time_created    INTEGER NOT NULL,
    time_updated    INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_session_project ON session(project_id);

CREATE TABLE IF NOT EXISTS message (
    id              TEXT PRIMARY KEY,
    session_id      TEXT NOT NULL REFERENCES session(id) ON DELETE CASCADE,
    data            TEXT NOT NULL,
    time_created    INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_message_session ON message(session_id, time_created);
CREATE INDEX IF NOT EXISTS idx_message_session_id ON message(session_id, id);

CREATE TABLE IF NOT EXISTS part (
    id              TEXT PRIMARY KEY,
    message_id      TEXT NOT NULL REFERENCES message(id) ON DELETE CASCADE,
    session_id      TEXT NOT NULL,
    data            TEXT NOT NULL,
    time_created    INTEGER NOT NULL,
    time_updated    INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_part_message ON part(message_id);
CREATE INDEX IF NOT EXISTS idx_part_session ON part(session_id);

CREATE TABLE IF NOT EXISTS permission_request (
    id              TEXT PRIMARY KEY,
    session_id      TEXT NOT NULL,
    tool            TEXT NOT NULL,
    input           TEXT NOT NULL,
    status          TEXT NOT NULL DEFAULT 'pending',
    response        TEXT,
    time_created    INTEGER NOT NULL
);

---------------------------------------------------------------------------
-- Plans & tasks
---------------------------------------------------------------------------

CREATE TABLE IF NOT EXISTS plan (
    id                      TEXT PRIMARY KEY,
    session_id              TEXT NOT NULL REFERENCES session(id) ON DELETE CASCADE,
    project_id              TEXT NOT NULL,
    directory               TEXT NOT NULL,
    title                   TEXT NOT NULL DEFAULT '',
    status                  TEXT NOT NULL DEFAULT 'open',
    model                   TEXT NOT NULL DEFAULT '',
    compaction_summary      TEXT NOT NULL DEFAULT '',
    breakdown_status        TEXT NOT NULL DEFAULT '',
    breakdown_warnings      TEXT NOT NULL DEFAULT '',
    draft_content           TEXT NOT NULL DEFAULT '',
    reasoning_mode          TEXT NOT NULL DEFAULT '',
    integration_merge_error TEXT NOT NULL DEFAULT '',
    archived_at             INTEGER NOT NULL DEFAULT 0,
    time_created            INTEGER NOT NULL,
    time_updated            INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_plan_session ON plan(session_id);
CREATE INDEX IF NOT EXISTS idx_plan_project ON plan(project_id);
CREATE INDEX IF NOT EXISTS idx_plan_status ON plan(status);

CREATE TABLE IF NOT EXISTS task (
    id              TEXT PRIMARY KEY,
    plan_id         TEXT NOT NULL REFERENCES plan(id) ON DELETE CASCADE,
    session_id      TEXT REFERENCES session(id) ON DELETE SET NULL,
    parent_task_id  TEXT REFERENCES task(id) ON DELETE SET NULL,
    title           TEXT NOT NULL,
    description     TEXT NOT NULL DEFAULT '',
    effort          TEXT NOT NULL DEFAULT 'M',
    complexity      TEXT NOT NULL DEFAULT 'medium',
    status          TEXT NOT NULL DEFAULT 'pending',
    dependencies    TEXT NOT NULL DEFAULT '[]',
    branch_name     TEXT NOT NULL DEFAULT '',
    pr_url          TEXT NOT NULL DEFAULT '',
    pr_number       INTEGER,
    order_index     INTEGER NOT NULL DEFAULT 0,
    worktree_path   TEXT NOT NULL DEFAULT '',
    chain_branch    TEXT NOT NULL DEFAULT '',
    pr_error        TEXT NOT NULL DEFAULT '',
    time_created    INTEGER NOT NULL,
    time_updated    INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_task_plan ON task(plan_id);
CREATE INDEX IF NOT EXISTS idx_task_status ON task(status);
CREATE INDEX IF NOT EXISTS idx_task_session ON task(session_id);

---------------------------------------------------------------------------
-- Compaction events
---------------------------------------------------------------------------

CREATE TABLE IF NOT EXISTS compaction_event (
    id                      TEXT PRIMARY KEY,
    session_id              TEXT NOT NULL,
    reason                  TEXT NOT NULL DEFAULT '',
    tokens_before           INTEGER NOT NULL DEFAULT 0,
    tokens_after            INTEGER NOT NULL DEFAULT 0,
    messages_before         INTEGER NOT NULL DEFAULT 0,
    messages_after          INTEGER NOT NULL DEFAULT 0,
    tier                    INTEGER NOT NULL DEFAULT 0,
    context_window_tokens   INTEGER NOT NULL DEFAULT 0,
    context_window_source   TEXT NOT NULL DEFAULT '',
    cache_reset             INTEGER NOT NULL DEFAULT 0,
    stable_prefix_tokens    INTEGER NOT NULL DEFAULT 0,
    prefix_hash             TEXT NOT NULL DEFAULT '',
    compaction_epoch        INTEGER NOT NULL DEFAULT 0,
    time_created            INTEGER NOT NULL,
    FOREIGN KEY (session_id) REFERENCES session(id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_compaction_event_session ON compaction_event(session_id);
CREATE INDEX IF NOT EXISTS idx_compaction_event_time ON compaction_event(time_created);

---------------------------------------------------------------------------
-- Session prompt queue
---------------------------------------------------------------------------

CREATE TABLE IF NOT EXISTS session_prompt_queue (
    id              TEXT PRIMARY KEY,
    session_id      TEXT NOT NULL REFERENCES session(id) ON DELETE CASCADE,
    content         TEXT NOT NULL,
    agent           TEXT NOT NULL DEFAULT 'build',
    model           TEXT NOT NULL DEFAULT '',
    reasoning_mode  TEXT NOT NULL DEFAULT '',
    viewport_width  INTEGER NOT NULL DEFAULT 0,
    viewport_height INTEGER NOT NULL DEFAULT 0,
    position        INTEGER NOT NULL,
    time_created    INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_session_prompt_queue_session_pos
    ON session_prompt_queue(session_id, position);

---------------------------------------------------------------------------
-- Notes
---------------------------------------------------------------------------

CREATE TABLE IF NOT EXISTS note (
    id              TEXT PRIMARY KEY,
    directory       TEXT NOT NULL,
    title           TEXT NOT NULL DEFAULT '',
    query           TEXT NOT NULL DEFAULT '',
    content         TEXT NOT NULL DEFAULT '',
    session_id      TEXT,
    source          TEXT NOT NULL DEFAULT 'ai',
    status          TEXT NOT NULL DEFAULT 'generating',
    version         INTEGER NOT NULL DEFAULT 0,
    embedding       BLOB,
    time_created    INTEGER NOT NULL,
    time_updated    INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_note_directory ON note(directory);
CREATE INDEX IF NOT EXISTS idx_note_session ON note(session_id);

CREATE TABLE IF NOT EXISTS note_version (
    id              TEXT PRIMARY KEY,
    note_id         TEXT NOT NULL REFERENCES note(id) ON DELETE CASCADE,
    version         INTEGER NOT NULL,
    content         TEXT NOT NULL DEFAULT '',
    created_at      INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_note_version_note ON note_version(note_id);

-- FTS5 full-text search index for note table.
CREATE VIRTUAL TABLE IF NOT EXISTS note_fts USING fts5(
    note_id UNINDEXED,
    title,
    content,
    query,
    tokenize='unicode61'
);
-- +goose StatementBegin
CREATE TRIGGER IF NOT EXISTS note_fts_insert AFTER INSERT ON note BEGIN
    INSERT INTO note_fts(note_id, title, content, query) VALUES (new.id, new.title, new.content, new.query);
END;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE TRIGGER IF NOT EXISTS note_fts_delete AFTER DELETE ON note BEGIN
    DELETE FROM note_fts WHERE note_id = old.id;
END;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE TRIGGER IF NOT EXISTS note_fts_update AFTER UPDATE ON note BEGIN
    DELETE FROM note_fts WHERE note_id = old.id;
    INSERT INTO note_fts(note_id, title, content, query) VALUES (new.id, new.title, new.content, new.query);
END;
-- +goose StatementEnd

---------------------------------------------------------------------------
-- Document index
---------------------------------------------------------------------------

CREATE TABLE IF NOT EXISTS doc_page_index (
    id              TEXT PRIMARY KEY,
    doc_path        TEXT NOT NULL,
    page_num        INTEGER NOT NULL,
    section_title   TEXT NOT NULL DEFAULT '',
    heading_level   INTEGER NOT NULL DEFAULT 0,
    keywords        TEXT NOT NULL DEFAULT '[]',
    labels          TEXT NOT NULL DEFAULT '[]',
    summary         TEXT NOT NULL DEFAULT '',
    content_hash    TEXT NOT NULL DEFAULT '',
    embedding       BLOB,
    indexed_at      INTEGER NOT NULL,
    UNIQUE(doc_path, page_num)
);
CREATE INDEX IF NOT EXISTS idx_doc_page_index_path ON doc_page_index(doc_path);

-- FTS5 full-text search index for doc_page_index.
CREATE VIRTUAL TABLE IF NOT EXISTS doc_page_fts USING fts5(
    page_id UNINDEXED,
    section_title,
    summary,
    labels,
    tokenize='unicode61'
);
-- +goose StatementBegin
CREATE TRIGGER IF NOT EXISTS doc_page_fts_insert AFTER INSERT ON doc_page_index BEGIN
    INSERT INTO doc_page_fts(page_id, section_title, summary, labels) VALUES (new.id, new.section_title, new.summary, new.labels);
END;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE TRIGGER IF NOT EXISTS doc_page_fts_delete AFTER DELETE ON doc_page_index BEGIN
    DELETE FROM doc_page_fts WHERE page_id = old.id;
END;
-- +goose StatementEnd
-- +goose StatementBegin
CREATE TRIGGER IF NOT EXISTS doc_page_fts_update AFTER UPDATE ON doc_page_index BEGIN
    DELETE FROM doc_page_fts WHERE page_id = old.id;
    INSERT INTO doc_page_fts(page_id, section_title, summary, labels) VALUES (new.id, new.section_title, new.summary, new.labels);
END;
-- +goose StatementEnd

---------------------------------------------------------------------------
-- Index excludes
---------------------------------------------------------------------------

CREATE TABLE IF NOT EXISTS index_excludes (
    id          TEXT PRIMARY KEY,
    directory   TEXT NOT NULL,
    pattern     TEXT NOT NULL,
    created_at  INTEGER NOT NULL,
    UNIQUE(directory, pattern)
);
CREATE INDEX IF NOT EXISTS idx_index_excludes_dir ON index_excludes(directory);

---------------------------------------------------------------------------
-- Agentic memory (formerly separate memory.db)
---------------------------------------------------------------------------

CREATE TABLE IF NOT EXISTS memory_session (
    id              TEXT PRIMARY KEY,
    name            TEXT NOT NULL DEFAULT '',
    created_at      INTEGER NOT NULL,
    last_accessed_at INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS memory_node (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    session_id  TEXT NOT NULL,
    type        TEXT NOT NULL,
    key         TEXT NOT NULL,
    content     TEXT NOT NULL DEFAULT '',
    question    TEXT NOT NULL DEFAULT '',
    response    TEXT NOT NULL DEFAULT '',
    topic_name  TEXT NOT NULL DEFAULT '',
    embedding   BLOB,
    summary     TEXT NOT NULL DEFAULT '',
    labels      TEXT NOT NULL DEFAULT '[]',
    "order"     INTEGER NOT NULL DEFAULT 0,
    created_at  INTEGER NOT NULL,
    accessed_at INTEGER NOT NULL,
    UNIQUE(session_id, key)
);
CREATE INDEX IF NOT EXISTS idx_mnode_session ON memory_node(session_id);
CREATE INDEX IF NOT EXISTS idx_mnode_session_type ON memory_node(session_id, type);
CREATE INDEX IF NOT EXISTS idx_mnode_topic ON memory_node(session_id, topic_name);
CREATE INDEX IF NOT EXISTS idx_mnode_order ON memory_node(session_id, "order");
CREATE INDEX IF NOT EXISTS idx_mnode_created ON memory_node(session_id, created_at);

CREATE TABLE IF NOT EXISTS memory_edge (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    session_id  TEXT NOT NULL,
    from_key    TEXT NOT NULL,
    to_key      TEXT NOT NULL,
    rel_type    TEXT NOT NULL DEFAULT 'related',
    weight      REAL NOT NULL DEFAULT 1.0,
    created_at  INTEGER NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_medge_session ON memory_edge(session_id);

CREATE TABLE IF NOT EXISTS memory_collection (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    name        TEXT NOT NULL UNIQUE,
    created_at  INTEGER NOT NULL
);

CREATE TABLE IF NOT EXISTS memory_document (
    id          INTEGER PRIMARY KEY AUTOINCREMENT,
    collection  TEXT NOT NULL DEFAULT 'default',
    content     TEXT NOT NULL,
    embedding   BLOB,
    created_at  INTEGER NOT NULL,
    UNIQUE(collection, content)
);
CREATE INDEX IF NOT EXISTS idx_memdoc_collection ON memory_document(collection);

-- +goose Down
DROP TABLE IF EXISTS memory_document;
DROP TABLE IF EXISTS memory_collection;
DROP TABLE IF EXISTS memory_edge;
DROP TABLE IF EXISTS memory_node;
DROP TABLE IF EXISTS memory_session;
DROP TABLE IF EXISTS index_excludes;
DROP TABLE IF EXISTS doc_page_index;
DROP TABLE IF EXISTS note_version;
DROP TABLE IF EXISTS note;
DROP TABLE IF EXISTS session_prompt_queue;
DROP TABLE IF EXISTS compaction_event;
DROP TABLE IF EXISTS task;
DROP TABLE IF EXISTS plan;
DROP TABLE IF EXISTS permission_request;
DROP TABLE IF EXISTS part;
DROP TABLE IF EXISTS message;
DROP TABLE IF EXISTS session;