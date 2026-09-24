-- +goose Up
-- Performance follow-ups: cost-audit findings on missing indexes.
--
-- idx_session_directory backs the directory-scoped session lookups in
-- store.go (List/ListAll/GetRecentTaskSummaries), which previously fell back
-- to a full table scan since session only had project_id/project indexed.
CREATE INDEX IF NOT EXISTS idx_session_directory ON session(directory);

-- idx_message_role backs the repeated `json_extract(data, '$.role') = 'user'`
-- WHERE-clause filters in GetUserPrompts/ListUserTasks/SearchMessagesFullText,
-- which previously required a full scan of the message table with no
-- expression index to narrow the JSON predicate before the join.
CREATE INDEX IF NOT EXISTS idx_message_role ON message(json_extract(data, '$.role'));

-- +goose Down
DROP INDEX IF EXISTS idx_message_role;
DROP INDEX IF EXISTS idx_session_directory;
