-- +goose Up
ALTER TABLE plan ADD COLUMN reasoning_mode TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE plan DROP COLUMN reasoning_mode;
