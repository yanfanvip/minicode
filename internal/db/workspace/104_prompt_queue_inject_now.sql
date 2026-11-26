-- +goose Up
-- Marks a queued prompt for mid-run injection ("send now" without aborting the
-- running agent). The agent loop materializes marked items as user messages at
-- the next safe point (after the current tool batch, before the next model
-- call) and continues the same turn — steering instead of interruption.
-- 0 = wait for the current loop to finish (default), 1 = inject at next step.
ALTER TABLE session_prompt_queue ADD COLUMN inject_now INTEGER NOT NULL DEFAULT 0;

-- +goose Down
ALTER TABLE session_prompt_queue DROP COLUMN inject_now;
