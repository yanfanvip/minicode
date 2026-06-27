-- +goose Up
-- Tag legacy plan breakdown sessions so they stay out of the coding session list.
UPDATE session
SET session_type = 'breakdown'
WHERE session_type = 'build' AND title LIKE 'Breakdown:%';

-- +goose Down
UPDATE session
SET session_type = 'build'
WHERE session_type = 'breakdown' AND title LIKE 'Breakdown:%';
