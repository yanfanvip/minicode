-- +goose Up
-- Add embedding vector column to note table for semantic search.
ALTER TABLE note ADD COLUMN embedding BLOB;

-- +goose Down
ALTER TABLE note DROP COLUMN embedding;
