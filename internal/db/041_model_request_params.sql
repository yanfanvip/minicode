-- +goose Up
ALTER TABLE model_preference ADD COLUMN request_params TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE model_preference DROP COLUMN request_params;
