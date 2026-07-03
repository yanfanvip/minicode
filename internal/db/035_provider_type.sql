-- +goose Up
ALTER TABLE provider_config ADD COLUMN provider_type TEXT NOT NULL DEFAULT 'openai_compat';

-- +goose Down
ALTER TABLE provider_config DROP COLUMN provider_type;
