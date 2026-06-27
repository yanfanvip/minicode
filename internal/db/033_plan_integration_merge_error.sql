-- +goose Up
ALTER TABLE plan ADD COLUMN integration_merge_error TEXT NOT NULL DEFAULT '';

-- +goose Down
-- SQLite does not support DROP COLUMN in older versions, so this is a no-op.
