-- +goose Up
-- FTS5 full-text search index for doc_page_index (section_title + summary + labels).
CREATE VIRTUAL TABLE IF NOT EXISTS doc_page_fts USING fts5(
    page_id UNINDEXED,
    section_title,
    summary,
    labels,
    tokenize='unicode61'
);

-- Populate with existing data.
INSERT INTO doc_page_fts(page_id, section_title, summary, labels)
    SELECT id, section_title, summary, labels FROM doc_page_index;

-- Triggers to keep the FTS index in sync.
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

-- +goose Down
DROP TRIGGER IF EXISTS doc_page_fts_update;
DROP TRIGGER IF EXISTS doc_page_fts_delete;
DROP TRIGGER IF EXISTS doc_page_fts_insert;
DROP TABLE IF EXISTS doc_page_fts;
