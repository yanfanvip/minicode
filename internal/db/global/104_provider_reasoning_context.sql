-- +goose Up
-- Per-provider tri-state control for echoing assistant thinking content
-- (reasoning_content) back into the request context:
--   'auto' (default) = decide by endpoint compatibility (reasoningHistoryPresets)
--   'on'             = always include thinking content in context
--   'off'            = never include thinking content in context
ALTER TABLE provider_config ADD COLUMN reasoning_context TEXT NOT NULL DEFAULT 'auto';

-- +goose Down
ALTER TABLE provider_config DROP COLUMN reasoning_context;
