-- +goose Up
ALTER TABLE compaction_event ADD COLUMN tier INTEGER NOT NULL DEFAULT 0;
ALTER TABLE compaction_event ADD COLUMN context_window_tokens INTEGER NOT NULL DEFAULT 0;
ALTER TABLE compaction_event ADD COLUMN context_window_source TEXT NOT NULL DEFAULT '';
ALTER TABLE compaction_event ADD COLUMN cache_reset INTEGER NOT NULL DEFAULT 0;
ALTER TABLE compaction_event ADD COLUMN stable_prefix_tokens INTEGER NOT NULL DEFAULT 0;
ALTER TABLE compaction_event ADD COLUMN prefix_hash TEXT NOT NULL DEFAULT '';
ALTER TABLE compaction_event ADD COLUMN compaction_epoch INTEGER NOT NULL DEFAULT 0;

-- +goose Down
ALTER TABLE compaction_event DROP COLUMN tier;
ALTER TABLE compaction_event DROP COLUMN context_window_tokens;
ALTER TABLE compaction_event DROP COLUMN context_window_source;
ALTER TABLE compaction_event DROP COLUMN cache_reset;
ALTER TABLE compaction_event DROP COLUMN stable_prefix_tokens;
ALTER TABLE compaction_event DROP COLUMN prefix_hash;
ALTER TABLE compaction_event DROP COLUMN compaction_epoch;
