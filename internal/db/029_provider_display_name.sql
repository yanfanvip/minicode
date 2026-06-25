-- +goose Up
ALTER TABLE provider_config ADD COLUMN display_name TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE provider_config DROP COLUMN display_name;
