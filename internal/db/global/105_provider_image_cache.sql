-- +goose Up
-- Per-provider tri-state control for keeping already-sent images verbatim
-- inside the current turn instead of degrading them to text placeholders
-- (dropSentImages), so repeats ride prompt cache-read pricing:
--   'off'  (default) = always degrade sent images (previous behavior)
--   'auto'           = keep images only when the endpoint has a usable
--                      prefix cache (llama.cpp local sessions have none)
--   'on'             = always keep sent images
ALTER TABLE provider_config ADD COLUMN image_cache TEXT NOT NULL DEFAULT 'off';

-- +goose Down
ALTER TABLE provider_config DROP COLUMN image_cache;
