-- +goose Up
-- Per-provider request body parameter policy (drop/override wire params for
-- proxy endpoints that reject certain fields).
ALTER TABLE provider_config ADD COLUMN param_policy TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE provider_config DROP COLUMN param_policy;
