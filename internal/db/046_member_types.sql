-- +goose Up
-- The declared type of a member or variable, as written in source. Field names
-- were captured but not their types, so a chain like s.db.QueryRow could not
-- resolve past the first hop: s -> Store was known, Store.db -> *db.DB was not.
ALTER TABLE symbol_index ADD COLUMN type_ref TEXT NOT NULL DEFAULT '';

CREATE INDEX IF NOT EXISTS idx_symbol_directory_typeref ON symbol_index(directory, type_ref);

-- +goose Down
DROP INDEX IF EXISTS idx_symbol_directory_typeref;
ALTER TABLE symbol_index DROP COLUMN type_ref;
