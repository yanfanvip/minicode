-- +goose Up
ALTER TABLE doc_page_index ADD COLUMN section_title TEXT NOT NULL DEFAULT '';
ALTER TABLE doc_page_index ADD COLUMN heading_level INTEGER NOT NULL DEFAULT 0;

-- +goose Down
ALTER TABLE doc_page_index DROP COLUMN heading_level;
ALTER TABLE doc_page_index DROP COLUMN section_title;
