-- +goose Up
ALTER TABLE model_preference ADD COLUMN context_window_tokens INTEGER NOT NULL DEFAULT 0;
ALTER TABLE model_capability ADD COLUMN context_window_tokens INTEGER NOT NULL DEFAULT 0;
ALTER TABLE model_capability ADD COLUMN context_window_source TEXT NOT NULL DEFAULT '';
ALTER TABLE model_capability ADD COLUMN context_window_probed_at INTEGER NOT NULL DEFAULT 0;

-- +goose Down
ALTER TABLE model_preference DROP COLUMN context_window_tokens;
ALTER TABLE model_capability DROP COLUMN context_window_tokens;
ALTER TABLE model_capability DROP COLUMN context_window_source;
ALTER TABLE model_capability DROP COLUMN context_window_probed_at;
