-- +goose Up
-- Lets the doc indexer skip re-hashing a file's full contents when its mtime
-- and size are unchanged since the last successful index (see
-- internal/indexer/indexer.go). The content hash remains the source of truth
-- whenever either value changes, so this only saves work for files that are
-- genuinely untouched between runs.
ALTER TABLE doc_page_index ADD COLUMN source_mtime INTEGER NOT NULL DEFAULT 0;
ALTER TABLE doc_page_index ADD COLUMN source_size INTEGER NOT NULL DEFAULT 0;

-- +goose Down
ALTER TABLE doc_page_index DROP COLUMN source_size;
ALTER TABLE doc_page_index DROP COLUMN source_mtime;
