-- +goose Up
-- Which backend produced each fact. tree-sitter is a syntax approximation; a
-- type-checked backend is authoritative for the files it covers. Without this the
-- two are indistinguishable, and a stored "precise" claim would survive being
-- copied to a machine where that backend is unavailable, which is the same way the
-- removed LSP placeholder claimed verification it never performed.
ALTER TABLE symbol_index ADD COLUMN source TEXT NOT NULL DEFAULT 'treesitter';
ALTER TABLE call_index ADD COLUMN source TEXT NOT NULL DEFAULT 'treesitter';

CREATE INDEX IF NOT EXISTS idx_symbol_directory_source ON symbol_index(directory, source);

-- What each backend managed on the last build, so an accuracy difference between
-- two machines is explainable rather than mysterious.
CREATE TABLE IF NOT EXISTS index_provenance (
    directory     TEXT NOT NULL,
    backend       TEXT NOT NULL,
    available     INTEGER NOT NULL DEFAULT 0,
    degraded      INTEGER NOT NULL DEFAULT 0,
    detail        TEXT NOT NULL DEFAULT '',
    files_covered INTEGER NOT NULL DEFAULT 0,
    updated_at    INTEGER NOT NULL,
    PRIMARY KEY (directory, backend)
);

-- +goose Down
DROP TABLE IF EXISTS index_provenance;
DROP INDEX IF EXISTS idx_symbol_directory_source;
ALTER TABLE call_index DROP COLUMN source;
ALTER TABLE symbol_index DROP COLUMN source;
