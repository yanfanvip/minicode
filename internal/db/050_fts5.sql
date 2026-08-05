-- +goose Up
-- FTS5 full-text search index for call graph nodes.
CREATE VIRTUAL TABLE IF NOT EXISTS call_node_fts USING fts5(
    symbol,
    package,
    signature,
    doc,
    tokenize='unicode61'
);

-- Populate the FTS table with existing data.
INSERT INTO call_node_fts(rowid, symbol, package, signature, doc)
    SELECT id, symbol, package, signature, doc FROM call_node;

-- Triggers to keep the FTS index in sync with call_node mutations.
-- +goose StatementBegin
CREATE TRIGGER IF NOT EXISTS call_node_fts_insert AFTER INSERT ON call_node BEGIN
    INSERT INTO call_node_fts(rowid, symbol, package, signature, doc) VALUES (new.id, new.symbol, new.package, new.signature, new.doc);
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER IF NOT EXISTS call_node_fts_delete AFTER DELETE ON call_node BEGIN
    DELETE FROM call_node_fts WHERE rowid = old.id;
END;
-- +goose StatementEnd

-- +goose StatementBegin
CREATE TRIGGER IF NOT EXISTS call_node_fts_update AFTER UPDATE ON call_node BEGIN
    DELETE FROM call_node_fts WHERE rowid = old.id;
    INSERT INTO call_node_fts(rowid, symbol, package, signature, doc) VALUES (new.id, new.symbol, new.package, new.signature, new.doc);
END;
-- +goose StatementEnd

-- +goose Down
DROP TRIGGER IF EXISTS call_node_fts_update;
DROP TRIGGER IF EXISTS call_node_fts_delete;
DROP TRIGGER IF EXISTS call_node_fts_insert;
DROP TABLE IF EXISTS call_node_fts;