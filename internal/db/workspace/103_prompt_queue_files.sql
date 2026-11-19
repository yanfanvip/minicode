-- +goose Up
-- Attach inline file attachments (e.g. images) to queued prompts so image + text
-- are emitted as a single user message when the queue item is drained. Previously
-- the frontend uploaded files immediately (creating a standalone file message)
-- while the text was queued, splitting one logical message into two and sending
-- the image before the text. The files column stores a JSON array of
-- {fileName, mediaType, data(base64)} blobs, empty string when no attachments.
ALTER TABLE session_prompt_queue ADD COLUMN files TEXT NOT NULL DEFAULT '';

-- +goose Down
ALTER TABLE session_prompt_queue DROP COLUMN files;
