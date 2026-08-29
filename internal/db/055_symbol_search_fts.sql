-- +goose Up
-- FTS5 index for symbol search: name + qualified_name + signature + doc + file_path.
CREATE VIRTUAL TABLE IF NOT EXISTS symbol_search_fts USING fts5(
    symbol_id UNINDEXED,
    name,
    qualified_name,
    signature,
    doc,
    file_path,
    tokenize='unicode61'
);

-- Populate with existing symbols.
INSERT INTO symbol_search_fts(symbol_id, name, qualified_name, signature, doc, file_path)
    SELECT id, name, qualified_name, signature, doc, file_path FROM symbol_index;

-- Triggers to keep FTS in sync with symbol_index mutations.
-- +goose StatementBegin
CREATE TRIGGER IF NOT EXISTS symbol_search_fts_insert AFTER INSERT ON symbol_index BEGIN
    INSERT INTO symbol_search_fts(symbol_id, name, qualified_name, signature, doc, file_path)
    VALUES (new.id, new.name, new.qualified_name, new.signature, new.doc, new.file_path);
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER IF NOT EXISTS symbol_search_fts_delete AFTER DELETE ON symbol_index BEGIN
    DELETE FROM symbol_search_fts WHERE symbol_id = old.id;
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER IF NOT EXISTS symbol_search_fts_update AFTER UPDATE ON symbol_index BEGIN
    DELETE FROM symbol_search_fts WHERE symbol_id = old.id;
    INSERT INTO symbol_search_fts(symbol_id, name, qualified_name, signature, doc, file_path)
    VALUES (new.id, new.name, new.qualified_name, new.signature, new.doc, new.file_path);
END;
-- +goose StatementEnd

-- +goose Down
DROP TRIGGER IF EXISTS symbol_search_fts_update;
DROP TRIGGER IF EXISTS symbol_search_fts_delete;
DROP TRIGGER IF EXISTS symbol_search_fts_insert;
DROP TABLE IF EXISTS symbol_search_fts;
