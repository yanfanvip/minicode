-- +goose Up
-- SCIP-style SymbolRole bitflags on each reference occurrence. Values mirror
-- scip.proto so the data stays interoperable: Definition=1, Import=2,
-- WriteAccess=4, ReadAccess=8, Generated=16, Test=32.
ALTER TABLE call_index ADD COLUMN roles INTEGER NOT NULL DEFAULT 0;

-- Visibility drives dead-code confidence: an exported symbol may be used by
-- consumers outside this workspace, so absence of references proves nothing.
ALTER TABLE symbol_index ADD COLUMN visibility TEXT NOT NULL DEFAULT '';

-- Symbol attributes that make a symbol ineligible for a dead-code verdict:
-- 1 = address taken (referenced without being called, so it may be invoked
--     indirectly as a callback or handler)
-- 2 = entry point (main, init, and similar roots)
-- 4 = referenced only from test files
ALTER TABLE symbol_index ADD COLUMN flags INTEGER NOT NULL DEFAULT 0;

-- SCIP Relationship. Kept in its own table rather than overloading call_index,
-- because "T implements I" is not an occurrence at a source position.
CREATE TABLE IF NOT EXISTS symbol_relation (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    directory       TEXT NOT NULL,
    from_symbol_id  INTEGER NOT NULL REFERENCES symbol_index(id) ON DELETE CASCADE,
    to_symbol_id    INTEGER NOT NULL REFERENCES symbol_index(id) ON DELETE CASCADE,
    kind            TEXT NOT NULL DEFAULT 'implementation',
    created_at      INTEGER NOT NULL,
    UNIQUE(directory, from_symbol_id, to_symbol_id, kind)
);

CREATE INDEX IF NOT EXISTS idx_relation_from ON symbol_relation(from_symbol_id);
CREATE INDEX IF NOT EXISTS idx_relation_to ON symbol_relation(to_symbol_id);
CREATE INDEX IF NOT EXISTS idx_relation_directory_kind ON symbol_relation(directory, kind);

-- +goose Down
DROP TABLE IF EXISTS symbol_relation;
ALTER TABLE symbol_index DROP COLUMN flags;
ALTER TABLE symbol_index DROP COLUMN visibility;
ALTER TABLE call_index DROP COLUMN roles;
