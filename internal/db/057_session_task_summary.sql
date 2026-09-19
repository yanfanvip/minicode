-- +goose Up
ALTER TABLE session ADD COLUMN task_summary TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE session DROP COLUMN task_summary;