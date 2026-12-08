package session

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/prasenjeet-symon/minicode/internal/db"
)

type Store struct {
	db *db.DB
}

func NewStore(database *db.DB) *Store {
	return &Store{db: database}
}

// DB returns the underlying database handle, used by helpers that operate on
// other tables (e.g. model capability records).
func (s *Store) DB() *db.DB { return s.db }

func (s *Store) Create(session *Session) error {
	_, err := s.db.ExecBusy(
		`INSERT INTO session (id, project_id, directory, title, model, session_type, permission, compaction_summary, task_summary, time_created, time_updated)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		session.ID, session.ProjectID, session.Directory, session.Title, session.Model, session.SessionType, session.Permission, session.CompactionSummary, session.TaskSummary, session.CreatedAt, session.UpdatedAt,
	)
	return err
}

func (s *Store) Get(id SessionID) (*Session, error) {
	row := s.db.QueryRow(
		`SELECT id, project_id, directory, title, model, session_type, permission, compaction_summary, task_summary, memory_tokens_saved, time_created, time_updated
		 FROM session WHERE id = ?`, id,
	)
	var sess Session
	err := row.Scan(&sess.ID, &sess.ProjectID, &sess.Directory, &sess.Title, &sess.Model, &sess.SessionType, &sess.Permission, &sess.CompactionSummary, &sess.TaskSummary, &sess.MemoryTokensSaved, &sess.CreatedAt, &sess.UpdatedAt)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get session: %w", err)
	}
	return &sess, nil
}

func (s *Store) List(directory string) ([]*Session, error) {
	// Coding sidebar: exclude internal/agent session types and plan-linked sessions.
	// Ordered by last activity (session update / newest message / newest part update).
	rows, err := s.db.Query(
		`SELECT s.id, s.project_id, s.directory, s.title, s.model, s.session_type, s.permission, s.compaction_summary, s.task_summary, s.memory_tokens_saved, s.time_created, s.time_updated,
		        MAX(s.time_updated,
		            COALESCE((SELECT MAX(m.time_created) FROM message m WHERE m.session_id = s.id), 0),
		            COALESCE((SELECT MAX(p.time_updated) FROM part p WHERE p.session_id = s.id), 0)) AS last_activity
		 FROM session s
		 WHERE s.directory = ?
		   AND s.session_type NOT IN ('note', 'index', 'search', 'plan', 'breakdown', 'callgraph')
		   AND s.id NOT IN (
		     SELECT session_id FROM plan WHERE session_id IS NOT NULL AND session_id != ''
		     UNION
		     SELECT session_id FROM task WHERE session_id IS NOT NULL AND session_id != ''
		   )
		 ORDER BY last_activity DESC`, directory,
	)
	if err != nil {
		return nil, fmt.Errorf("list sessions: %w", err)
	}
	defer rows.Close()

	var sessions []*Session
	for rows.Next() {
		var sess Session
		if err := rows.Scan(&sess.ID, &sess.ProjectID, &sess.Directory, &sess.Title, &sess.Model, &sess.SessionType, &sess.Permission, &sess.CompactionSummary, &sess.TaskSummary, &sess.MemoryTokensSaved, &sess.CreatedAt, &sess.UpdatedAt, &sess.LastActivity); err != nil {
			return nil, err
		}
		sessions = append(sessions, &sess)
	}
	return sessions, nil
}

// SessionLastActivity returns the most recent activity timestamp (ms) for a
// session: max of the session's own time_updated, the newest message creation
// and the newest part update. Used by the archived-session guard.
func (s *Store) SessionLastActivity(sessionID SessionID) (int64, error) {
	row := s.db.QueryRow(
		`SELECT MAX(s.time_updated,
		            COALESCE((SELECT MAX(m.time_created) FROM message m WHERE m.session_id = s.id), 0),
		            COALESCE((SELECT MAX(p.time_updated) FROM part p WHERE p.session_id = s.id), 0))
		 FROM session s WHERE s.id = ?`, sessionID,
	)
	var last sql.NullInt64
	if err := row.Scan(&last); err != nil {
		return 0, fmt.Errorf("session last activity: %w", err)
	}
	return last.Int64, nil
}

// ListAll returns all sessions for a directory regardless of session_type,
// used by cache monitoring to include plan/coding sessions in usage stats.
func (s *Store) ListAll(directory string) ([]*Session, error) {
	rows, err := s.db.Query(
		`SELECT id, project_id, directory, title, model, session_type, permission, compaction_summary, task_summary, memory_tokens_saved, time_created, time_updated
		 FROM session
		 WHERE directory = ?
		 ORDER BY time_updated DESC`, directory,
	)
	if err != nil {
		return nil, fmt.Errorf("list all sessions: %w", err)
	}
	defer rows.Close()

	var sessions []*Session
	for rows.Next() {
		var sess Session
		if err := rows.Scan(&sess.ID, &sess.ProjectID, &sess.Directory, &sess.Title, &sess.Model, &sess.SessionType, &sess.Permission, &sess.CompactionSummary, &sess.TaskSummary, &sess.MemoryTokensSaved, &sess.CreatedAt, &sess.UpdatedAt); err != nil {
			return nil, err
		}
		sessions = append(sessions, &sess)
	}
	return sessions, nil
}

func (s *Store) Update(session *Session) error {
	_, err := s.db.ExecBusy(
		`UPDATE session SET project_id = ?, directory = ?, title = ?, model = ?, session_type = ?, permission = ?, compaction_summary = ?, task_summary = ?, time_updated = ? WHERE id = ?`,
		session.ProjectID, session.Directory, session.Title, session.Model, session.SessionType, session.Permission, session.CompactionSummary, session.TaskSummary, session.UpdatedAt, session.ID,
	)
	return err
}

// UpdateMemoryTokensSaved atomically increments memory_tokens_saved by delta (may be negative).
// delta is clamped above at 1_000_000_000 to prevent overflow; negative values are
// preserved so callers can track memory overhead accurately.
func (s *Store) UpdateMemoryTokensSaved(id SessionID, delta int) error {
	// Clamp delta so the running total stays in a safe range.
	// MAX_TOKENS = 1 billion tokens ≈ 4 GB of text — far beyond any realistic session.
	const maxTokens = 1_000_000_000
	if delta > maxTokens {
		delta = maxTokens
	}
	_, err := s.db.ExecBusy(
		`UPDATE session SET memory_tokens_saved = MIN(?, memory_tokens_saved + ?), time_updated = ? WHERE id = ?`,
		maxTokens, delta, Now(), id,
	)
	return err
}

// UpdateCompactionSummary updates only the compaction_summary column for a session,
// avoiding the race condition of overwriting other fields (e.g., title, model) that
// may have changed concurrently.
func (s *Store) UpdateCompactionSummary(id SessionID, summary string) error {
	_, err := s.db.ExecBusy(
		`UPDATE session SET compaction_summary = ?, time_updated = ? WHERE id = ?`,
		summary, Now(), id,
	)
	return err
}

// UpdateTaskSummary updates only the task_summary column for a session. A
// missing session is an error: silently reporting success would let the model
// believe its TODO list/progress was persisted while it was not.
func (s *Store) UpdateTaskSummary(id SessionID, summary string) error {
	res, err := s.db.ExecBusy(
		`UPDATE session SET task_summary = ?, time_updated = ? WHERE id = ?`,
		summary, Now(), id,
	)
	if err != nil {
		return err
	}
	if n, e := res.RowsAffected(); e == nil && n == 0 {
		return fmt.Errorf("session %s not found", id)
	}
	return nil
}

// GetRecentTaskSummaries returns the most recent n sessions that have a non-empty
// task_summary, ordered by time_updated DESC. Excludes the current session.
// Automatic digests ("[auto] " failure stubs, "[handoff] " summaries written at
// turn end) are excluded: the handoff digest of the previous session is instead
// injected on the new conversation's first turn by the agent loop.
func (s *Store) GetRecentTaskSummaries(directory string, excludeID SessionID, n int) ([]*Session, error) {
	rows, err := s.db.Query(
		`SELECT id, title, task_summary, time_updated
			 FROM session
			 WHERE directory = ?
			   AND task_summary != ''
			   AND task_summary NOT LIKE '[auto]%'
			   AND task_summary NOT LIKE '[handoff]%'
			   AND id != ?
			   AND session_type NOT IN ('note', 'index', 'search', 'callgraph')
			 ORDER BY time_updated DESC
			 LIMIT ?`,
		directory, excludeID, n,
	)
	if err != nil {
		return nil, fmt.Errorf("get recent task summaries: %w", err)
	}
	defer rows.Close()

	var sessions []*Session
	for rows.Next() {
		var sess Session
		if err := rows.Scan(&sess.ID, &sess.Title, &sess.TaskSummary, &sess.UpdatedAt); err != nil {
			return nil, err
		}
		sessions = append(sessions, &sess)
	}
	return sessions, nil
}

func (s *Store) Delete(id SessionID) error {
	if _, err := s.db.ExecBusy(`DELETE FROM session_item WHERE session_id = ?`, id); err != nil {
		return fmt.Errorf("delete session items: %w", err)
	}
	_, err := s.db.ExecBusy(`DELETE FROM session WHERE id = ?`, id)
	return err
}

// DeleteMessagesAfter removes all messages (and their parts via CASCADE) strictly after
// afterMessageID in the same session. The anchor message is kept.
func (s *Store) DeleteMessagesAfter(sessionID SessionID, afterMessageID MessageID) error {
	_, err := s.db.ExecBusy(
		`DELETE FROM message WHERE session_id = ? AND id > ?`,
		sessionID, afterMessageID,
	)
	if err != nil {
		return fmt.Errorf("delete messages after %s: %w", afterMessageID, err)
	}
	return nil
}

// DeleteMessagesFrom removes the message itself and everything after it (and their
// parts via CASCADE) in the same session. Used to drop a failed assistant reply
// before resuming the agent loop, keeping all earlier history intact.
func (s *Store) DeleteMessagesFrom(sessionID SessionID, fromMessageID MessageID) error {
	_, err := s.db.ExecBusy(
		`DELETE FROM message WHERE session_id = ? AND id >= ?`,
		sessionID, fromMessageID,
	)
	if err != nil {
		return fmt.Errorf("delete messages from %s: %w", fromMessageID, err)
	}
	return nil
}

// AppendContinuation seals a truncated assistant reply and appends a new user
// message that steers the model to keep going. The truncated reply is kept in
// context (its finish is rewritten to "stop" so the loop treats it as a normal
// finished turn) instead of being deleted: if the resumed loop then fails, the
// partial output is still on disk and the user can retry again.
//
// Both writes happen in one transaction so a half-applied continuation cannot
// leave the session with a dangling user prompt and a still-truncated reply.
func (s *Store) AppendContinuation(sessionID SessionID, assistantID MessageID, finish string, userMsg *MessageInfo, prompt string) error {
	tx, err := s.db.Begin()
	if err != nil {
		return fmt.Errorf("begin continuation tx: %w", err)
	}
	defer tx.Rollback()

	// Resume point semantics: everything after the truncated reply is dropped
	// (same as DeleteMessagesFrom), only the truncated reply itself survives.
	if _, err := tx.Exec(
		`DELETE FROM message WHERE session_id = ? AND id > ?`,
		sessionID, assistantID,
	); err != nil {
		return fmt.Errorf("delete messages after %s: %w", assistantID, err)
	}

	// Seal the truncated reply: mark it finished normally and clear any error so
	// history replay keeps it and the UI drops its "continue" banner.
	if err := updateMessageInTx(tx, assistantID, func(m *MessageInfo) {
		m.Finish = &finish
		m.Error = nil
	}); err != nil {
		return fmt.Errorf("seal truncated message: %w", err)
	}

	if _, err := insertMessageTx(tx, userMsg); err != nil {
		return fmt.Errorf("insert continuation message: %w", err)
	}
	textData, _ := json.Marshal(TextPartData{Text: prompt})
	part := &Part{
		ID:        NewPartID(),
		MessageID: userMsg.ID,
		SessionID: sessionID,
		Type:      PartText,
		Data:      textData,
		CreatedAt: Now(),
		UpdatedAt: Now(),
	}
	// The data column holds the whole Part (see CreatePart), not just its payload.
	rawPart, err := json.Marshal(part)
	if err != nil {
		return fmt.Errorf("marshal continuation part: %w", err)
	}
	if _, err := tx.Exec(
		`INSERT INTO part (id, message_id, session_id, data, time_created, time_updated) VALUES (?, ?, ?, ?, ?, ?)`,
		part.ID, part.MessageID, part.SessionID, string(rawPart), part.CreatedAt, part.UpdatedAt,
	); err != nil {
		return fmt.Errorf("insert continuation part: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit continuation: %w", err)
	}
	return nil
}

// insertMessageTx writes a message row inside an existing transaction.
func insertMessageTx(tx *sql.Tx, msg *MessageInfo) (MessageID, error) {
	data, err := json.Marshal(msg)
	if err != nil {
		return "", fmt.Errorf("marshal message: %w", err)
	}
	if _, err := tx.Exec(
		`INSERT INTO message (id, session_id, data, time_created) VALUES (?, ?, ?, ?)`,
		msg.ID, msg.SessionID, string(data), msg.CreatedAt,
	); err != nil {
		return "", err
	}
	return msg.ID, nil
}

// updateMessageInTx loads a message inside a transaction, applies mutate and
// writes it back. Used by continuation sealing, which must not race with
// concurrent part updates on the same message.
func updateMessageInTx(tx *sql.Tx, id MessageID, mutate func(*MessageInfo)) error {
	var data string
	if err := tx.QueryRow(`SELECT data FROM message WHERE id = ?`, id).Scan(&data); err != nil {
		return err
	}
	var msg MessageInfo
	if err := json.Unmarshal([]byte(data), &msg); err != nil {
		return fmt.Errorf("unmarshal message: %w", err)
	}
	mutate(&msg)
	raw, err := json.Marshal(&msg)
	if err != nil {
		return fmt.Errorf("marshal message: %w", err)
	}
	_, err = tx.Exec(`UPDATE message SET data = ? WHERE id = ?`, string(raw), id)
	return err
}

// Message operations

func (s *Store) CreateMessage(msg *MessageInfo) error {
	data, err := json.Marshal(msg)
	if err != nil {
		return fmt.Errorf("marshal message: %w", err)
	}
	_, err = s.db.ExecBusy(
		`INSERT INTO message (id, session_id, data, time_created) VALUES (?, ?, ?, ?)`,
		msg.ID, msg.SessionID, string(data), msg.CreatedAt,
	)
	return err
}

func (s *Store) UpdateMessage(msg *MessageInfo) error {
	data, err := json.Marshal(msg)
	if err != nil {
		return fmt.Errorf("marshal message: %w", err)
	}
	_, err = s.db.ExecBusy(
		`UPDATE message SET data = ? WHERE id = ?`,
		string(data), msg.ID,
	)
	return err
}

func (s *Store) GetMessages(sessionID SessionID, before MessageID, limit int) ([]*MessageWithParts, error) {
	var rows *sql.Rows
	var err error
	if before != "" {
		// Return the N messages immediately before the cursor, in ascending order.
		// Fetching DESC then re-sorting ASC mirrors the initial-load path and avoids
		// returning the oldest N messages in the session instead of the previous page.
		rows, err = s.db.Query(
			`SELECT id, session_id, data, time_created FROM (
			   SELECT id, session_id, data, time_created FROM message
			   WHERE session_id = ? AND id < ?
			   ORDER BY id DESC LIMIT ?
			 ) ORDER BY id ASC`,
			sessionID, before, limit,
		)
	} else {
		// Return the most recent N messages in ascending order.
		// Fetching DESC then re-sorting ASC in a subquery ensures the caller
		// always sees the latest messages, not the oldest N.
		rows, err = s.db.Query(
			`SELECT id, session_id, data, time_created FROM (
			   SELECT id, session_id, data, time_created FROM message
			   WHERE session_id = ? ORDER BY id DESC LIMIT ?
			 ) ORDER BY id ASC`,
			sessionID, limit,
		)
	}
	if err != nil {
		return nil, fmt.Errorf("get messages: %w", err)
	}
	defer rows.Close()

	var result []*MessageWithParts
	var messageIDs []MessageID
	for rows.Next() {
		var id, sessionID, data string
		var timeCreated int64
		if err := rows.Scan(&id, &sessionID, &data, &timeCreated); err != nil {
			return nil, err
		}
		var msg MessageInfo
		if err := json.Unmarshal([]byte(data), &msg); err != nil {
			return nil, fmt.Errorf("unmarshal message: %w", err)
		}
		result = append(result, &MessageWithParts{Info: msg})
		messageIDs = append(messageIDs, MessageID(id))
	}

	// Batch-fetch all parts in a single query instead of N+1 individual queries.
	partsMap, err := s.getPartsByMessageIDs(messageIDs)
	if err != nil {
		return nil, err
	}
	for _, msg := range result {
		msg.Parts = partsMap[msg.Info.ID]
		if msg.Parts == nil {
			msg.Parts = []Part{} // ensure non-nil
		}
	}
	return result, nil
}

// GetMessagesAfter returns messages with id > after for the given session,
// ordered ascending. Used by the incremental polling API.
func (s *Store) GetMessagesAfter(sessionID SessionID, after MessageID, limit int) ([]*MessageWithParts, error) {
	rows, err := s.db.Query(
		`SELECT id, session_id, data, time_created FROM message
		 WHERE session_id = ? AND id > ? ORDER BY id ASC LIMIT ?`,
		sessionID, after, limit,
	)
	if err != nil {
		return nil, fmt.Errorf("get messages after: %w", err)
	}
	defer rows.Close()

	var result []*MessageWithParts
	var messageIDs []MessageID
	for rows.Next() {
		var id, sessionID, data string
		var timeCreated int64
		if err := rows.Scan(&id, &sessionID, &data, &timeCreated); err != nil {
			return nil, err
		}
		var msg MessageInfo
		if err := json.Unmarshal([]byte(data), &msg); err != nil {
			return nil, fmt.Errorf("unmarshal message: %w", err)
		}
		result = append(result, &MessageWithParts{Info: msg})
		messageIDs = append(messageIDs, MessageID(id))
	}

	// Batch-fetch all parts in a single query instead of N+1 individual queries.
	partsMap, err := s.getPartsByMessageIDs(messageIDs)
	if err != nil {
		return nil, err
	}
	for _, msg := range result {
		msg.Parts = partsMap[msg.Info.ID]
		if msg.Parts == nil {
			msg.Parts = []Part{} // ensure non-nil
		}
	}
	return result, nil
}

// GetMessagePage returns a cursor page for UI.
// - before=="" && after=="" → latest `limit` messages; HasMoreNewer=false
// - before!="" → id < before; sets HasMoreOlder via limit+1
// - after!="" → id > after; sets HasMoreNewer
func (s *Store) GetMessagePage(sessionID SessionID, before, after MessageID, limit int) (*MessagePage, error) {
	if limit <= 0 {
		limit = 50
	}
	fetch := limit + 1
	page := &MessagePage{Items: []*MessageWithParts{}}

	if after != "" {
		rows, err := s.GetMessagesAfter(sessionID, after, fetch)
		if err != nil {
			return nil, err
		}
		if len(rows) > limit {
			page.HasMoreNewer = true
			rows = rows[:limit]
		}
		page.Items = rows
		return page, nil
	}

	rows, err := s.GetMessages(sessionID, before, fetch)
	if err != nil {
		return nil, err
	}
	if len(rows) > limit {
		page.HasMoreOlder = true
		// Extra row is the oldest in the ASC set — drop index 0
		rows = rows[1:]
	}
	page.Items = rows
	if before == "" {
		page.HasMoreNewer = false
	}
	return page, nil
}

func (s *Store) GetMessagesAround(sessionID SessionID, around MessageID, limit int) (*MessagePage, error) {
	if limit <= 0 {
		limit = 50
	}
	target, err := s.GetMessage(around)
	if err != nil {
		return nil, err
	}
	if target == nil || target.Info.SessionID != sessionID {
		return nil, nil // handler → 404
	}
	// Probe older side for hasMoreOlder only — window starts AT the target message
	// so History locate shows "from this message downward".
	olderProbe, err := s.GetMessagePage(sessionID, around, "", 1)
	if err != nil {
		return nil, err
	}
	newer, err := s.GetMessagePage(sessionID, "", around, limit)
	if err != nil {
		return nil, err
	}
	items := make([]*MessageWithParts, 0, 1+len(newer.Items))
	items = append(items, target)
	items = append(items, newer.Items...)
	return &MessagePage{
		Items:        items,
		HasMoreOlder: olderProbe.HasMoreOlder || len(olderProbe.Items) > 0,
		HasMoreNewer: newer.HasMoreNewer,
	}, nil
}

func (s *Store) GetMessage(messageID MessageID) (*MessageWithParts, error) {
	row := s.db.QueryRow(
		`SELECT id, session_id, data, time_created FROM message WHERE id = ?`, messageID,
	)
	var id, sessionID, data string
	var timeCreated int64
	if err := row.Scan(&id, &sessionID, &data, &timeCreated); err != nil {
		if err == sql.ErrNoRows {
			return nil, nil
		}
		return nil, err
	}
	var msg MessageInfo
	if err := json.Unmarshal([]byte(data), &msg); err != nil {
		return nil, err
	}
	parts, err := s.GetParts(messageID)
	if err != nil {
		return nil, err
	}
	return &MessageWithParts{Info: msg, Parts: parts}, nil
}

// UserPrompt is a lightweight struct returned by GetUserPrompts, containing only
// the information needed by the history sidebar — no full parts are loaded.
type UserPrompt struct {
	ID        string `json:"id"`
	Text      string `json:"text"`
	CreatedAt int64  `json:"createdAt"`
}

// GetUserPrompts returns all user text messages for a session, extracting the
// first text part's content from the part table. This is used by the history
// sidebar to show all user questions without loading the full message+parts array.
func (s *Store) GetUserPrompts(sessionID SessionID) ([]*UserPrompt, error) {
	rows, err := s.db.Query(
		`SELECT m.id, m.time_created, json_extract(p.data, '$.data')
		 FROM message m
		 JOIN part p ON p.message_id = m.id AND json_extract(p.data, '$.type') = 'text'
		 WHERE m.session_id = ?
		   AND json_extract(m.data, '$.role') = 'user'
		 ORDER BY m.id ASC`, sessionID,
	)
	if err != nil {
		return nil, fmt.Errorf("get user prompts: %w", err)
	}
	defer rows.Close()

	var result []*UserPrompt
	for rows.Next() {
		var id string
		var timeCreated int64
		var partData string
		if err := rows.Scan(&id, &timeCreated, &partData); err != nil {
			return nil, err
		}
		var text string
		var tp TextPartData
		if err := json.Unmarshal([]byte(partData), &tp); err == nil {
			text = tp.Text
		}
		if text == "" {
			continue
		}
		result = append(result, &UserPrompt{
			ID:        id,
			Text:      text,
			CreatedAt: timeCreated,
		})
	}
	return result, nil
}

// Part operations — store the full Part JSON (including type) in the data column.

func (s *Store) CreatePart(part *Part) error {
	// Marshal the full Part into the data column so type is preserved
	data, err := json.Marshal(part)
	if err != nil {
		return fmt.Errorf("marshal part: %w", err)
	}
	_, err = s.db.ExecBusy(
		`INSERT INTO part (id, message_id, session_id, data, time_created, time_updated) VALUES (?, ?, ?, ?, ?, ?)`,
		part.ID, part.MessageID, part.SessionID, string(data), part.CreatedAt, part.UpdatedAt,
	)
	return err
}

func (s *Store) UpdatePart(part *Part) error {
	data, err := json.Marshal(part)
	if err != nil {
		return fmt.Errorf("marshal part: %w", err)
	}
	_, err = s.db.ExecBusy(
		`UPDATE part SET data = ?, time_updated = ? WHERE id = ?`,
		string(data), part.UpdatedAt, part.ID,
	)
	return err
}

func (s *Store) GetParts(messageID MessageID) ([]Part, error) {
	rows, err := s.db.Query(
		`SELECT data FROM part WHERE message_id = ? ORDER BY id ASC`, messageID,
	)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	var parts []Part
	for rows.Next() {
		var data string
		if err := rows.Scan(&data); err != nil {
			return nil, err
		}
		var p Part
		if err := json.Unmarshal([]byte(data), &p); err != nil {
			return nil, fmt.Errorf("unmarshal part: %w", err)
		}
		parts = append(parts, p)
	}
	return parts, nil
}

// getPartsByMessageIDs fetches parts for multiple message IDs in a single query,
// eliminating the N+1 pattern when loading messages with their parts.
func (s *Store) getPartsByMessageIDs(ids []MessageID) (map[MessageID][]Part, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	// Build a placeholder clause: (?, ?, ..., ?)
	placeholders := make([]string, len(ids))
	args := make([]interface{}, len(ids))
	for i, id := range ids {
		placeholders[i] = "?"
		args[i] = string(id)
	}
	query := fmt.Sprintf(
		`SELECT message_id, data FROM part WHERE message_id IN (%s) ORDER BY id ASC`,
		strings.Join(placeholders, ","),
	)
	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	result := make(map[MessageID][]Part, len(ids))
	for rows.Next() {
		var messageID, data string
		if err := rows.Scan(&messageID, &data); err != nil {
			return nil, err
		}
		var p Part
		if err := json.Unmarshal([]byte(data), &p); err != nil {
			return nil, fmt.Errorf("unmarshal part: %w", err)
		}
		result[MessageID(messageID)] = append(result[MessageID(messageID)], p)
	}
	return result, nil
}

func (s *Store) GetPart(partID PartID) (*Part, error) {
	row := s.db.QueryRow(
		`SELECT data FROM part WHERE id = ?`, partID,
	)
	var data string
	err := row.Scan(&data)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var p Part
	if err := json.Unmarshal([]byte(data), &p); err != nil {
		return nil, fmt.Errorf("unmarshal part: %w", err)
	}
	return &p, nil
}

// --- History query types and methods ---

// HistorySession is a lightweight session summary for the history tool.
type HistorySession struct {
	ID          SessionID `json:"id"`
	Title       string    `json:"title"`
	UpdatedAt   int64     `json:"updatedAt"`
	Running     bool      `json:"running"`
	Interrupted bool      `json:"interrupted"`
}

// HistoryTask is a user message summary for the history tool.
type HistoryTask struct {
	SessionID    SessionID `json:"sessionId"`
	SessionTitle string    `json:"sessionTitle"`
	MessageID    MessageID `json:"messageId"`
	Text         string    `json:"text"`
	Summary      string    `json:"summary,omitempty"` // assistant reply summary for this task
	Finish       string    `json:"finish,omitempty"`  // assistant finish reason: "stop", "interrupt", etc.
	CreatedAt    int64     `json:"createdAt"`
	Running      bool      `json:"running"`
	Interrupted  bool      `json:"interrupted"`
}

// HistoryDetail is the full detail of a conversation for the history tool.
type HistoryDetail struct {
	SessionID         SessionID        `json:"id"`
	Title             string           `json:"title"`
	CompactionSummary string           `json:"compactionSummary,omitempty"`
	Messages          []HistoryMessage `json:"messages"`
	Running           bool             `json:"running"`
	Interrupted       bool             `json:"interrupted"`
}

// HistoryMessage is a simplified message in the detail view.
type HistoryMessage struct {
	ID        MessageID   `json:"id"`
	Role      MessageRole `json:"role"`
	Text      string      `json:"text"`
	CreatedAt int64       `json:"createdAt"`
}

// HistorySearchResult is a single search hit.
type HistorySearchResult struct {
	SessionID    SessionID `json:"sessionId"`
	SessionTitle string    `json:"sessionTitle"`
	MessageID    MessageID `json:"messageId"`
	Text         string    `json:"text"`
	CreatedAt    int64     `json:"createdAt"`
}

// ListSessions returns lightweight session info for the given directory,
// ordered by most recently updated.
func (s *Store) ListSessions(directory string, limit int) ([]*HistorySession, error) {
	rows, err := s.db.Query(
		`SELECT id, title, time_updated FROM session
		 WHERE directory = ?
		   AND session_type NOT IN ('note', 'index', 'search', 'callgraph')
		 ORDER BY time_updated DESC
		 LIMIT ?`, directory, limit,
	)
	if err != nil {
		return nil, fmt.Errorf("list sessions: %w", err)
	}
	defer rows.Close()

	var result []*HistorySession
	for rows.Next() {
		var h HistorySession
		if err := rows.Scan(&h.ID, &h.Title, &h.UpdatedAt); err != nil {
			return nil, err
		}
		result = append(result, &h)
	}
	return result, nil
}

// ListUserTasks returns the latest user messages with their assistant reply
// summary and finish status, optionally filtered to a specific session.
func (s *Store) ListUserTasks(directory string, sessionID SessionID, limit int) ([]*HistoryTask, error) {
	var rows *sql.Rows
	var err error
	// Subquery: for each user message, find the FINAL assistant response's text and finish reason.
	// Find the last assistant message (with text) in the same conversational turn.
	// A "turn" is the span between two user messages that have text parts (real user input),
	// as opposed to user messages that only carry tool results.
	// We identify the next "real" user message via a subquery that also checks for text parts.
	// part.data is the full Part JSON, so text lives at $.data.text.
	const baseQuery = `SELECT m.id, m.session_id, s.title, m.time_created,
	                          json_extract(p.data, '$.data.text'),
	                          (SELECT json_extract(ap.data, '$.data.text')
	                           FROM part ap
	                           JOIN message am ON am.id = ap.message_id
	                           WHERE am.session_id = m.session_id
	                             AND am.id > m.id
	                             AND am.id < (SELECT COALESCE(min(nm.id), 9223372036854775807)
	                                          FROM message nm
	                                          JOIN part np ON np.message_id = nm.id
	                                          WHERE nm.session_id = m.session_id
	                                            AND nm.id > m.id
	                                            AND json_extract(nm.data, '$.role') = 'user'
	                                            AND json_extract(np.data, '$.type') = 'text')
	                             AND json_extract(am.data, '$.role') = 'assistant'
	                             AND json_extract(ap.data, '$.type') = 'text'
	                           ORDER BY am.id DESC
	                           LIMIT 1) AS reply_text,
	                          (SELECT json_extract(am.data, '$.finish')
	                           FROM message am
	                           WHERE am.session_id = m.session_id
	                             AND am.id > m.id
	                             AND am.id < (SELECT COALESCE(min(nm.id), 9223372036854775807)
	                                          FROM message nm
	                                          JOIN part np ON np.message_id = nm.id
	                                          WHERE nm.session_id = m.session_id
	                                            AND nm.id > m.id
	                                            AND json_extract(nm.data, '$.role') = 'user'
	                                            AND json_extract(np.data, '$.type') = 'text')
	                             AND json_extract(am.data, '$.role') = 'assistant'
	                           ORDER BY am.id DESC
	                           LIMIT 1) AS finish
	                   FROM message m
	                   JOIN session s ON s.id = m.session_id
	                   JOIN part p ON p.message_id = m.id
	                   WHERE s.directory = ?
	                     AND json_extract(m.data, '$.role') = 'user'
	                     AND json_extract(p.data, '$.type') = 'text'`

	if sessionID != "" {
		rows, err = s.db.Query(
			baseQuery+` AND m.session_id = ?
			            ORDER BY m.time_created DESC
			            LIMIT ?`, directory, sessionID, limit,
		)
	} else {
		rows, err = s.db.Query(
			baseQuery+` ORDER BY m.time_created DESC
			            LIMIT ?`, directory, limit,
		)
	}
	if err != nil {
		return nil, fmt.Errorf("list user tasks: %w", err)
	}
	defer rows.Close()

	var result []*HistoryTask
	for rows.Next() {
		var t HistoryTask
		var userText sql.NullString
		var replyText, finish sql.NullString
		if err := rows.Scan(&t.MessageID, &t.SessionID, &t.SessionTitle, &t.CreatedAt, &userText, &replyText, &finish); err != nil {
			return nil, err
		}
		if userText.Valid {
			t.Text = userText.String
		}
		if replyText.Valid {
			t.Summary = replyText.String
		}
		if finish.Valid {
			t.Finish = finish.String
		}
		result = append(result, &t)
	}
	return result, nil
}

// GetConversationDetail returns the full conversation for a session,
// with assistant text only (no tool calls, no reasoning).
func (s *Store) GetConversationDetail(sessionID SessionID, limit int) (*HistoryDetail, error) {
	sess, err := s.Get(sessionID)
	if err != nil {
		return nil, err
	}
	if sess == nil {
		return nil, fmt.Errorf("session not found: %s", sessionID)
	}

	detail := &HistoryDetail{
		SessionID:         sess.ID,
		Title:             sess.Title,
		CompactionSummary: sess.CompactionSummary,
	}

	// Get recent messages
	msgs, err := s.GetMessages(sessionID, "", limit)
	if err != nil {
		return nil, err
	}

	for _, mw := range msgs {
		role := mw.Info.Role
		if role == "" {
			continue
		}
		var textParts []string
		for _, p := range mw.Parts {
			if p.Type == PartText {
				var td TextPartData
				if err := json.Unmarshal(p.Data, &td); err == nil && td.Text != "" {
					textParts = append(textParts, td.Text)
				}
			}
		}
		if len(textParts) == 0 {
			continue
		}
		detail.Messages = append(detail.Messages, HistoryMessage{
			ID:        mw.Info.ID,
			Role:      role,
			Text:      strings.Join(textParts, "\n"),
			CreatedAt: mw.Info.CreatedAt,
		})
	}

	// Determine interruption state from last assistant message
	for i := len(msgs) - 1; i >= 0; i-- {
		if msgs[i].Info.Role == RoleAssistant {
			finish := msgs[i].Info.Finish
			if finish == nil || (*finish != "stop" && *finish != "") {
				detail.Interrupted = true
			}
			break
		}
	}

	return detail, nil
}

// SearchMessagesFullText performs text search on user message content using LIKE,
// optionally scoped to a single session.
func (s *Store) SearchMessagesFullText(directory string, query string, sessionID SessionID, limit int) ([]*HistorySearchResult, error) {
	likePattern := "%" + query + "%"
	var rows *sql.Rows
	var err error
	// Part rows store the FULL Part struct in the data column (see
	// CreatePart/UpdatePart), so a text part's actual text lives nested at
	// $.data.text, not top-level $.text — the top level only has id/type/etc.
	if sessionID != "" {
		rows, err = s.db.Query(
			`SELECT m.id, m.session_id, s.title, m.time_created, p.data
				 FROM message m
				 JOIN session s ON s.id = m.session_id
				 JOIN part p ON p.message_id = m.id
				 WHERE m.session_id = ?
				   AND json_extract(m.data, '$.role') = 'user'
				   AND json_extract(p.data, '$.type') = 'text'
				   AND json_extract(p.data, '$.data.text') LIKE ?
				 ORDER BY m.time_created DESC
				 LIMIT ?`, sessionID, likePattern, limit,
		)
	} else {
		rows, err = s.db.Query(
			`SELECT m.id, m.session_id, s.title, m.time_created, p.data
				 FROM message m
				 JOIN session s ON s.id = m.session_id
				 JOIN part p ON p.message_id = m.id
				 WHERE s.directory = ?
				   AND json_extract(m.data, '$.role') = 'user'
				   AND json_extract(p.data, '$.type') = 'text'
				   AND json_extract(p.data, '$.data.text') LIKE ?
				 ORDER BY m.time_created DESC
				 LIMIT ?`, directory, likePattern, limit,
		)
	}
	if err != nil {
		return nil, fmt.Errorf("search messages: %w", err)
	}
	defer rows.Close()

	var result []*HistorySearchResult
	for rows.Next() {
		var r HistorySearchResult
		var partData string
		if err := rows.Scan(&r.MessageID, &r.SessionID, &r.SessionTitle, &r.CreatedAt, &partData); err != nil {
			return nil, err
		}
		var part Part
		if err := json.Unmarshal([]byte(partData), &part); err == nil {
			var td TextPartData
			if err := json.Unmarshal(part.Data, &td); err == nil {
				r.Text = td.Text
			}
		}
		result = append(result, &r)
	}
	return result, nil
}
