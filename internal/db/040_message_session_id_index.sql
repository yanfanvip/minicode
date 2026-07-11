-- +goose Up
CREATE INDEX IF NOT EXISTS idx_message_session_id ON message(session_id, id);

-- +goose Down
DROP INDEX IF EXISTS idx_message_session_id;
