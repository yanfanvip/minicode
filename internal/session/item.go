package session

import (
	"fmt"

	"github.com/prasenjeet-symon/minicode/internal/id"
)

// Session item kinds: what a recorded finding means.
const (
	ItemKindIssue = "issue" // a problem discovered during execution
	ItemKindTodo  = "todo"  // an unfinished task
	ItemKindInfo  = "info"  // a key fact worth carrying over
)

// Session item statuses. Only open items are injected into L1 context.
const (
	ItemStatusOpen = "open"
	ItemStatusDone = "done"
)

// SessionItem is a single finding recorded by the agent via the task_summary
// tool (kind=issue/todo/info). Unlike the free-form task_summary text, items
// are structured and carry a status so unfinished work can be filtered,
// injected into later turns/sessions and marked done once handled.
type SessionItem struct {
	ID        string    `json:"id"`
	SessionID SessionID `json:"sessionId"`
	Kind      string    `json:"kind"`
	Content   string    `json:"content"`
	Status    string    `json:"status"`
	CreatedAt int64     `json:"createdAt"`
	UpdatedAt int64     `json:"updatedAt"`
}

// OpenItem pairs a session item with its session title so items gathered from
// several sessions carry their origin when injected together.
type OpenItem struct {
	SessionItem
	SessionTitle string `json:"sessionTitle"`
}

// ValidItemKind reports whether kind is a known item kind.
func ValidItemKind(kind string) bool {
	switch kind {
	case ItemKindIssue, ItemKindTodo, ItemKindInfo:
		return true
	}
	return false
}

// ValidItemStatus reports whether status is a known item status.
func ValidItemStatus(status string) bool {
	return status == ItemStatusOpen || status == ItemStatusDone
}

// AddSessionItem records a new finding for a session with status=open and
// returns the stored item (including its generated id, needed to mark it done).
func (s *Store) AddSessionItem(sessionID SessionID, kind, content string) (*SessionItem, error) {
	if !ValidItemKind(kind) {
		return nil, fmt.Errorf("unknown item kind %q", kind)
	}
	now := Now()
	item := &SessionItem{
		ID:        id.NewSessionItemID(),
		SessionID: sessionID,
		Kind:      kind,
		Content:   content,
		Status:    ItemStatusOpen,
		CreatedAt: now,
		UpdatedAt: now,
	}
	_, err := s.db.ExecBusy(
		`INSERT INTO session_item (id, session_id, kind, content, status, time_created, time_updated)
		 VALUES (?, ?, ?, ?, ?, ?, ?)`,
		item.ID, item.SessionID, item.Kind, item.Content, item.Status, item.CreatedAt, item.UpdatedAt,
	)
	if err != nil {
		return nil, fmt.Errorf("add session item: %w", err)
	}
	return item, nil
}

// SetSessionItemStatus marks an item open or done.
func (s *Store) SetSessionItemStatus(itemID, status string) error {
	if !ValidItemStatus(status) {
		return fmt.Errorf("unknown item status %q", status)
	}
	res, err := s.db.ExecBusy(
		`UPDATE session_item SET status = ?, time_updated = ? WHERE id = ?`,
		status, Now(), itemID,
	)
	if err != nil {
		return fmt.Errorf("update session item: %w", err)
	}
	if n, err := res.RowsAffected(); err == nil && n == 0 {
		return fmt.Errorf("item %s not found", itemID)
	}
	return nil
}

// ListSessionItems returns the items of one session. Empty kind or status
// disables the corresponding filter.
func (s *Store) ListSessionItems(sessionID SessionID, kind, status string) ([]*SessionItem, error) {
	query := `SELECT id, session_id, kind, content, status, time_created, time_updated
	          FROM session_item WHERE session_id = ?`
	args := []any{sessionID}
	if kind != "" {
		query += ` AND kind = ?`
		args = append(args, kind)
	}
	if status != "" {
		query += ` AND status = ?`
		args = append(args, status)
	}
	query += ` ORDER BY time_updated DESC`

	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, fmt.Errorf("list session items: %w", err)
	}
	defer rows.Close()

	var items []*SessionItem
	for rows.Next() {
		var it SessionItem
		if err := rows.Scan(&it.ID, &it.SessionID, &it.Kind, &it.Content, &it.Status, &it.CreatedAt, &it.UpdatedAt); err != nil {
			return nil, err
		}
		items = append(items, &it)
	}
	return items, nil
}

// ListOpenItems returns open items across the sessions of one directory
// (including the current session — its own open items must survive turn
// boundaries and compaction too), newest first. Internal session types are
// excluded with the same filter as GetRecentTaskSummaries.
func (s *Store) ListOpenItems(directory string, limit int) ([]*OpenItem, error) {
	rows, err := s.db.Query(
		`SELECT i.id, i.session_id, i.kind, i.content, i.status, i.time_created, i.time_updated, s.title
		 FROM session_item i
		 JOIN session s ON s.id = i.session_id
		 WHERE s.directory = ?
		   AND i.status = 'open'
		   AND s.session_type NOT IN ('note', 'index', 'search', 'callgraph')
		 ORDER BY i.time_updated DESC
		 LIMIT ?`,
		directory, limit,
	)
	if err != nil {
		return nil, fmt.Errorf("list open items: %w", err)
	}
	defer rows.Close()

	var items []*OpenItem
	for rows.Next() {
		var it OpenItem
		if err := rows.Scan(&it.ID, &it.SessionID, &it.Kind, &it.Content, &it.Status, &it.CreatedAt, &it.UpdatedAt, &it.SessionTitle); err != nil {
			return nil, err
		}
		items = append(items, &it)
	}
	return items, nil
}
