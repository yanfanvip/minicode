-- +goose Up
CREATE TABLE IF NOT EXISTS symbol_index (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    directory       TEXT NOT NULL,
    language        TEXT NOT NULL DEFAULT '',
    package         TEXT NOT NULL DEFAULT '',
    name            TEXT NOT NULL DEFAULT '',
    qualified_name  TEXT NOT NULL DEFAULT '',
    kind            TEXT NOT NULL DEFAULT 'function',
    file_path       TEXT NOT NULL DEFAULT '',
    line            INTEGER NOT NULL DEFAULT 0,
    end_line        INTEGER NOT NULL DEFAULT 0,
    signature       TEXT NOT NULL DEFAULT '',
    doc             TEXT NOT NULL DEFAULT '',
    start_byte      INTEGER NOT NULL DEFAULT 0,
    end_byte        INTEGER NOT NULL DEFAULT 0,
    created_at      INTEGER NOT NULL,
    updated_at      INTEGER NOT NULL,
    UNIQUE(directory, qualified_name)
);

CREATE INDEX IF NOT EXISTS idx_symbol_directory_name ON symbol_index(directory, name);
CREATE INDEX IF NOT EXISTS idx_symbol_directory_package ON symbol_index(directory, package);
CREATE INDEX IF NOT EXISTS idx_symbol_directory_file ON symbol_index(directory, file_path);
CREATE INDEX IF NOT EXISTS idx_symbol_directory_kind_name ON symbol_index(directory, kind, name);

CREATE TABLE IF NOT EXISTS import_index (
    id              INTEGER PRIMARY KEY AUTOINCREMENT,
    directory       TEXT NOT NULL,
    file_path       TEXT NOT NULL DEFAULT '',
    import_path     TEXT NOT NULL DEFAULT '',
    alias           TEXT NOT NULL DEFAULT '',
    line            INTEGER NOT NULL DEFAULT 0,
    is_stdlib       INTEGER NOT NULL DEFAULT 0,
    created_at      INTEGER NOT NULL,
    updated_at      INTEGER NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_import_directory_file ON import_index(directory, file_path);
CREATE INDEX IF NOT EXISTS idx_import_directory_path ON import_index(directory, import_path);

CREATE TABLE IF NOT EXISTS call_index (
    id                  INTEGER PRIMARY KEY AUTOINCREMENT,
    directory           TEXT NOT NULL,
    caller_symbol_id    INTEGER NOT NULL REFERENCES symbol_index(id) ON DELETE CASCADE,
    callee_symbol_id    INTEGER NOT NULL REFERENCES symbol_index(id) ON DELETE CASCADE,
    call_type           TEXT NOT NULL DEFAULT 'direct',
    file_path           TEXT NOT NULL DEFAULT '',
    line                INTEGER NOT NULL DEFAULT 0,
    start_byte          INTEGER NOT NULL DEFAULT 0,
    end_byte            INTEGER NOT NULL DEFAULT 0,
    created_at          INTEGER NOT NULL,
    UNIQUE(directory, caller_symbol_id, callee_symbol_id, call_type, file_path, line)
);

CREATE INDEX IF NOT EXISTS idx_call_caller ON call_index(caller_symbol_id);
CREATE INDEX IF NOT EXISTS idx_call_callee ON call_index(callee_symbol_id);
CREATE INDEX IF NOT EXISTS idx_call_directory_file ON call_index(directory, file_path);

-- +goose Down
DROP TABLE IF EXISTS call_index;
DROP TABLE IF EXISTS import_index;
DROP TABLE IF EXISTS symbol_index;
