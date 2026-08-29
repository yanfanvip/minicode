-- +goose Up
-- FTS5 full-text search index for note table (title + content + query).
CREATE VIRTUAL TABLE IF NOT EXISTS note_fts USING fts5(
    note_id UNINDEXED,
    title,
    content,
    query,
    tokenize='unicode61'
);

-- Populate the FTS table with existing data.
INSERT INTO note_fts(note_id, title, content, query)
    SELECT id, title, content, query FROM note;

-- Triggers to keep the FTS index in sync with note mutations.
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

-- +goose Down
DROP TRIGGER IF EXISTS note_fts_update;
DROP TRIGGER IF EXISTS note_fts_delete;
DROP TRIGGER IF EXISTS note_fts_insert;
DROP TABLE IF EXISTS note_fts;
