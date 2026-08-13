-- +goose Up
-- Agentic memory tables, migrated from the formerly separate memory.db.
-- Table names prefixed with "memory_" to avoid collision with core tables
-- (e.g. "session" which has a different schema).

CREATE TABLE IF NOT EXISTS memory_session (
    id                  TEXT PRIMARY KEY,
    name                TEXT NOT NULL DEFAULT '',
    created_at          INTEGER NOT NULL,
    last_accessed_at    INTEGER NOT NULL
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
