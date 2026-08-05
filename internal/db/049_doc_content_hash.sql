-- +goose Up
ALTER TABLE doc_page_index ADD COLUMN content_hash TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE doc_page_index DROP COLUMN content_hash;
