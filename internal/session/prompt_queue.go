package session

import (
	"database/sql"
	"encoding/json"
	"fmt"

	"github.com/prasenjeet-symon/minicode/internal/id"
)

type PromptQueueID = id.PromptQueueID

func NewPromptQueueID() PromptQueueID { return id.NewPromptQueueID() }

// PromptQueueItem is a queued user prompt waiting for the current agent loop to finish.
type PromptQueueItem struct {
	ID             PromptQueueID `json:"id"`
	SessionID      SessionID     `json:"sessionId"`
	Content        string        `json:"content"`
	Agent          string        `json:"agent"`
	Model          string        `json:"model,omitempty"`
	ReasoningMode  string        `json:"reasoningMode,omitempty"`
	ViewportWidth  int           `json:"viewportWidth,omitempty"`
	ViewportHeight int           `json:"viewportHeight,omitempty"`
	// Files carries inline attachments (e.g. images) for the queued prompt so the
	// file + text are emitted as a single user message when the item is drained.
	// Stored as a JSON blob in the files column.
	Files []FilePartData `json:"files,omitempty"`
	// InjectNow marks the item for mid-run injection ("send now" steering): the
	// running agent loop turns it into a user message at the next safe point
	// instead of aborting the current turn. Items without this flag keep
	// waiting for the loop to finish.
	InjectNow bool  `json:"injectNow,omitempty"`
	Position  int   `json:"position"`
	CreatedAt int64 `json:"createdAt"`
}

func (s *Store) ListPromptQueue(sessionID SessionID) ([]*PromptQueueItem, error) {
	rows, err := s.db.Query(
		`SELECT id, session_id, content, agent, model, reasoning_mode, viewport_width, viewport_height, files, inject_now, position, time_created
		 FROM session_prompt_queue WHERE session_id = ? ORDER BY position ASC, time_created ASC`,
		sessionID,
	)
	if err != nil {
		return nil, fmt.Errorf("list prompt queue: %w", err)
	}
	defer rows.Close()

	var items []*PromptQueueItem
	for rows.Next() {
		item, err := scanPromptQueueItem(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, item)
	}
	if items == nil {
		items = []*PromptQueueItem{}
	}
	return items, nil
}

func (s *Store) GetPromptQueueItem(sessionID SessionID, itemID PromptQueueID) (*PromptQueueItem, error) {
	row := s.db.QueryRow(
		`SELECT id, session_id, content, agent, model, reasoning_mode, viewport_width, viewport_height, files, inject_now, position, time_created
		 FROM session_prompt_queue WHERE session_id = ? AND id = ?`,
		sessionID, itemID,
	)
	item, err := scanPromptQueueItem(row)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	return item, err
}

func (s *Store) EnqueuePrompt(item *PromptQueueItem) error {
	if item.ID == "" {
		item.ID = NewPromptQueueID()
	}
	if item.CreatedAt == 0 {
		item.CreatedAt = Now()
	}
	if item.Agent == "" {
		item.Agent = "build"
	}
	var maxPos sql.NullInt64
	err := s.db.QueryRow(
		`SELECT MAX(position) FROM session_prompt_queue WHERE session_id = ?`,
		item.SessionID,
	).Scan(&maxPos)
	if err != nil {
		return fmt.Errorf("prompt queue max position: %w", err)
	}
	item.Position = 1
	if maxPos.Valid {
		item.Position = int(maxPos.Int64) + 1
	}
	filesJSON := ""
	if len(item.Files) > 0 {
		if b, err := json.Marshal(item.Files); err == nil {
			filesJSON = string(b)
		}
	}
	injectNow := 0
	if item.InjectNow {
		injectNow = 1
	}
	_, err = s.db.ExecBusy(
		`INSERT INTO session_prompt_queue
		 (id, session_id, content, agent, model, reasoning_mode, viewport_width, viewport_height, files, inject_now, position, time_created)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		item.ID, item.SessionID, item.Content, item.Agent, item.Model, item.ReasoningMode,
		item.ViewportWidth, item.ViewportHeight, filesJSON, injectNow, item.Position, item.CreatedAt,
	)
	if err != nil {
		return fmt.Errorf("enqueue prompt: %w", err)
	}
	return nil
}

func (s *Store) UpdatePromptQueueContent(sessionID SessionID, itemID PromptQueueID, content string) error {
	res, err := s.db.ExecBusy(
		`UPDATE session_prompt_queue SET content = ? WHERE session_id = ? AND id = ?`,
		content, sessionID, itemID,
	)
	if err != nil {
		return fmt.Errorf("update prompt queue: %w", err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return sql.ErrNoRows
	}
	return nil
}

func (s *Store) DeletePromptQueueItem(sessionID SessionID, itemID PromptQueueID) error {
	_, err := s.db.ExecBusy(
		`DELETE FROM session_prompt_queue WHERE session_id = ? AND id = ?`,
		sessionID, itemID,
	)
	return err
}

// MarkPromptInjectNow marks a queued prompt for mid-run injection so the running
// agent loop picks it up at the next safe point instead of the current turn
// being aborted ("send now" steering).
func (s *Store) MarkPromptInjectNow(sessionID SessionID, itemID PromptQueueID) error {
	res, err := s.db.ExecBusy(
		`UPDATE session_prompt_queue SET inject_now = 1 WHERE session_id = ? AND id = ?`,
		sessionID, itemID,
	)
	if err != nil {
		return fmt.Errorf("mark prompt inject now: %w", err)
	}
	n, _ := res.RowsAffected()
	if n == 0 {
		return sql.ErrNoRows
	}
	return nil
}

// TakeInjectNowPrompts removes and returns all queued prompts marked for mid-run
// injection (FIFO among marked items), so the agent loop can turn them into user
// messages at the next safe point. Unmarked items are left untouched.
func (s *Store) TakeInjectNowPrompts(sessionID SessionID) ([]*PromptQueueItem, error) {
	rows, err := s.db.Query(
		`SELECT id, session_id, content, agent, model, reasoning_mode, viewport_width, viewport_height, files, inject_now, position, time_created
		 FROM session_prompt_queue WHERE session_id = ? AND inject_now = 1 ORDER BY position ASC, time_created ASC`,
		sessionID,
	)
	if err != nil {
		return nil, fmt.Errorf("take inject-now prompts: %w", err)
	}
	var items []*PromptQueueItem
	for rows.Next() {
		item, err := scanPromptQueueItem(rows)
		if err != nil {
			rows.Close()
			return nil, err
		}
		items = append(items, item)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("take inject-now prompts: %w", err)
	}
	if len(items) == 0 {
		return nil, nil
	}
	if _, err := s.db.ExecBusy(
		`DELETE FROM session_prompt_queue WHERE session_id = ? AND inject_now = 1`,
		sessionID,
	); err != nil {
		return nil, fmt.Errorf("take inject-now prompts: %w", err)
	}
	return items, nil
}

// PeekPromptFIFO returns the next queued prompt without removing it. Items
// marked for mid-run injection ("send now") jump the line so they run first
// when the queue is drained; the rest keep FIFO order.
func (s *Store) PeekPromptFIFO(sessionID SessionID) (*PromptQueueItem, error) {
	row := s.db.QueryRow(
		`SELECT id, session_id, content, agent, model, reasoning_mode, viewport_width, viewport_height, files, inject_now, position, time_created
		 FROM session_prompt_queue WHERE session_id = ? ORDER BY inject_now DESC, position ASC, time_created ASC LIMIT 1`,
		sessionID,
	)
	item, err := scanPromptQueueItem(row)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	return item, err
}

// DequeuePromptFIFO removes and returns the earliest queued prompt, or nil if empty.
func (s *Store) DequeuePromptFIFO(sessionID SessionID) (*PromptQueueItem, error) {
	item, err := s.PeekPromptFIFO(sessionID)
	if err != nil || item == nil {
		return item, err
	}
	if err := s.DeletePromptQueueItem(sessionID, item.ID); err != nil {
		return nil, err
	}
	return item, nil
}

type promptQueueScanner interface {
	Scan(dest ...any) error
}

func scanPromptQueueItem(row promptQueueScanner) (*PromptQueueItem, error) {
	var item PromptQueueItem
	var filesJSON string
	var injectNow int64
	err := row.Scan(
		&item.ID, &item.SessionID, &item.Content, &item.Agent, &item.Model, &item.ReasoningMode,
		&item.ViewportWidth, &item.ViewportHeight, &filesJSON, &injectNow, &item.Position, &item.CreatedAt,
	)
	if err != nil {
		return nil, err
	}
	item.InjectNow = injectNow != 0
	if filesJSON != "" {
		if err := json.Unmarshal([]byte(filesJSON), &item.Files); err != nil {
			// Non-fatal: a corrupt files blob should not break queue listing.
			item.Files = nil
		}
	}
	return &item, nil
}
