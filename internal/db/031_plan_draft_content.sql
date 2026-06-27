-- +goose Up
ALTER TABLE plan ADD COLUMN draft_content TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE plan DROP COLUMN draft_content;
