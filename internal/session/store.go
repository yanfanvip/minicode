package session

import (
	"database/sql"
	"encoding/json"
	"fmt"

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
	_, err := s.db.Exec(
		`INSERT INTO session (id, project_id, directory, title, model, session_type, permission, compaction_summary, time_created, time_updated)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		session.ID, session.ProjectID, session.Directory, session.Title, session.Model, session.SessionType, session.Permission, session.CompactionSummary, session.CreatedAt, session.UpdatedAt,
	)
	return err
}

func (s *Store) Get(id SessionID) (*Session, error) {
	row := s.db.QueryRow(
		`SELECT id, project_id, directory, title, model, session_type, permission, compaction_summary, memory_tokens_saved, time_created, time_updated
		 FROM session WHERE id = ?`, id,
	)
	var sess Session
	err := row.Scan(&sess.ID, &sess.ProjectID, &sess.Directory, &sess.Title, &sess.Model, &sess.SessionType, &sess.Permission, &sess.CompactionSummary, &sess.MemoryTokensSaved, &sess.CreatedAt, &sess.UpdatedAt)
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
	rows, err := s.db.Query(
		`SELECT id, project_id, directory, title, model, session_type, permission, compaction_summary, memory_tokens_saved, time_created, time_updated
		 FROM session
		 WHERE directory = ?
		   AND session_type NOT IN ('note', 'index', 'search', 'plan', 'breakdown', 'callgraph')
		   AND id NOT IN (
		     SELECT session_id FROM plan WHERE session_id IS NOT NULL AND session_id != ''
		     UNION
		     SELECT session_id FROM task WHERE session_id IS NOT NULL AND session_id != ''
		   )
		 ORDER BY time_updated DESC`, directory,
	)
	if err != nil {
		return nil, fmt.Errorf("list sessions: %w", err)
	}
	defer rows.Close()

	var sessions []*Session
	for rows.Next() {
		var sess Session
		if err := rows.Scan(&sess.ID, &sess.ProjectID, &sess.Directory, &sess.Title, &sess.Model, &sess.SessionType, &sess.Permission, &sess.CompactionSummary, &sess.MemoryTokensSaved, &sess.CreatedAt, &sess.UpdatedAt); err != nil {
			return nil, err
		}
		sessions = append(sessions, &sess)
	}
	return sessions, nil
}

// ListAll returns all sessions for a directory regardless of session_type,
// used by cache monitoring to include plan/coding sessions in usage stats.
func (s *Store) ListAll(directory string) ([]*Session, error) {
	rows, err := s.db.Query(
		`SELECT id, project_id, directory, title, model, session_type, permission, compaction_summary, memory_tokens_saved, time_created, time_updated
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
		if err := rows.Scan(&sess.ID, &sess.ProjectID, &sess.Directory, &sess.Title, &sess.Model, &sess.SessionType, &sess.Permission, &sess.CompactionSummary, &sess.MemoryTokensSaved, &sess.CreatedAt, &sess.UpdatedAt); err != nil {
			return nil, err
		}
		sessions = append(sessions, &sess)
	}
	return sessions, nil
}

func (s *Store) Update(session *Session) error {
	_, err := s.db.Exec(
		`UPDATE session SET project_id = ?, directory = ?, title = ?, model = ?, session_type = ?, permission = ?, compaction_summary = ?, time_updated = ? WHERE id = ?`,
		session.ProjectID, session.Directory, session.Title, session.Model, session.SessionType, session.Permission, session.CompactionSummary, session.UpdatedAt, session.ID,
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
	_, err := s.db.Exec(
		`UPDATE session SET memory_tokens_saved = MIN(?, memory_tokens_saved + ?), time_updated = ? WHERE id = ?`,
		maxTokens, delta, Now(), id,
	)
	return err
}

// UpdateCompactionSummary updates only the compaction_summary column for a session,
// avoiding the race condition of overwriting other fields (e.g., title, model) that
// may have changed concurrently.
func (s *Store) UpdateCompactionSummary(id SessionID, summary string) error {
	_, err := s.db.Exec(
		`UPDATE session SET compaction_summary = ?, time_updated = ? WHERE id = ?`,
		summary, Now(), id,
	)
	return err
}

func (s *Store) Delete(id SessionID) error {
	_, err := s.db.Exec(`DELETE FROM session WHERE id = ?`, id)
	return err
}

// DeleteMessagesAfter removes all messages (and their parts via CASCADE) strictly after
// afterMessageID in the same session. The anchor message is kept.
func (s *Store) DeleteMessagesAfter(sessionID SessionID, afterMessageID MessageID) error {
	_, err := s.db.Exec(
		`DELETE FROM message WHERE session_id = ? AND id > ?`,
		sessionID, afterMessageID,
	)
	if err != nil {
		return fmt.Errorf("delete messages after %s: %w", afterMessageID, err)
	}
	return nil
}

// Message operations

func (s *Store) CreateMessage(msg *MessageInfo) error {
	data, err := json.Marshal(msg)
	if err != nil {
		return fmt.Errorf("marshal message: %w", err)
	}
	_, err = s.db.Exec(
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
	_, err = s.db.Exec(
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
		parts, err := s.GetParts(MessageID(id))
		if err != nil {
			return nil, err
		}
		result = append(result, &MessageWithParts{Info: msg, Parts: parts})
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
		parts, err := s.GetParts(MessageID(id))
		if err != nil {
			return nil, err
		}
		result = append(result, &MessageWithParts{Info: msg, Parts: parts})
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
	_, err = s.db.Exec(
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
	_, err = s.db.Exec(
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
