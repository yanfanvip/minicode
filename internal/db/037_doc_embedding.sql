-- +goose Up
ALTER TABLE doc_page_index ADD COLUMN embedding BLOB;
ALTER TABLE doc_page_index ADD COLUMN summary TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE doc_page_index DROP COLUMN summary;
ALTER TABLE doc_page_index DROP COLUMN embedding;
