-- +goose Up
-- Add end_line column to call_node for precise symbol region targeting.
ALTER TABLE call_node ADD COLUMN end_line INTEGER NOT NULL DEFAULT 0;

-- +goose Down
ALTER TABLE call_node DROP COLUMN end_line;
