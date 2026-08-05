-- +goose Up
-- What content each source file had when it was last indexed, so staleness is a
-- comparison rather than a guess.
--
-- source_mtime is the file's modification time as observed *before* it was read.
-- Comparing that against the current mtime has no race: a write landing between the
-- read and this record changes the mtime away from the stored value, so the next
-- check sees a mismatch. Storing "when we indexed" instead would make such a write
-- look older than the index and be missed forever.
--
-- The comparison is for inequality, not "newer". A checkout of an older revision
-- moves a file backwards in time, and that is just as much a change.
--
-- This cannot be derived from symbol_index. A file that legitimately produces no
-- symbols has no row there, so it would look permanently unindexed and be
-- re-extracted on every check; and a file deleted from disk would only be noticed if
-- it had contributed symbols.
CREATE TABLE IF NOT EXISTS file_index (
    directory    TEXT    NOT NULL,
    file_path    TEXT    NOT NULL,
    source_mtime INTEGER NOT NULL,
    indexed_at   INTEGER NOT NULL,
    PRIMARY KEY (directory, file_path)
);

CREATE INDEX IF NOT EXISTS idx_file_index_directory ON file_index(directory);

-- +goose Down
DROP INDEX IF EXISTS idx_file_index_directory;
DROP TABLE IF EXISTS file_index;
