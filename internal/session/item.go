package session

import (
	"database/sql"
	"errors"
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

// ErrItemAlreadyOpen reports that an identical item (same session, kind and
// content) is already open. Callers get the existing item back so the model can
// reuse its id instead of piling duplicates into the injected checklist.
var ErrItemAlreadyOpen = errors.New("item already open")

// findOpenItem returns an identical open item of the same session, if any.
func (s *Store) findOpenItem(sessionID SessionID, kind, content string) (*SessionItem, error) {
	row := s.db.QueryRow(
		`SELECT id, session_id, kind, content, status, time_created, time_updated
		 FROM session_item
		 WHERE session_id = ? AND kind = ? AND content = ? AND status = ?
		 ORDER BY time_updated DESC LIMIT 1`,
		sessionID, kind, content, ItemStatusOpen,
	)
	var it SessionItem
	if err := row.Scan(&it.ID, &it.SessionID, &it.Kind, &it.Content, &it.Status, &it.CreatedAt, &it.UpdatedAt); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	return &it, nil
}

// AddSessionItem records a new finding for a session with status=open and
// returns the stored item (including its generated id, needed to mark it done).
//
// Recording is idempotent per (session, kind, content) while the item stays
// open: agents restate the same TODO across turns and steps, and duplicates
// would crowd the open-items block injected into L1. The existing item is
// returned with duplicate=true semantics handled by the caller.
func (s *Store) AddSessionItem(sessionID SessionID, kind, content string) (*SessionItem, error) {
	if !ValidItemKind(kind) {
		return nil, fmt.Errorf("unknown item kind %q", kind)
	}
	if existing, err := s.findOpenItem(sessionID, kind, content); err == nil && existing != nil {
		return existing, ErrItemAlreadyOpen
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
	return s.ListOpenItemsFor(directory, "", limit)
}

// ListOpenItemsFor is ListOpenItems plus the items of one session regardless of
// its directory. A session may run in a subdirectory of its project
// (session.directory != session.project_id), so a pure directory filter would
// hide the items the session just recorded from its own checklist.
func (s *Store) ListOpenItemsFor(directory string, sessionID SessionID, limit int) ([]*OpenItem, error) {
	return s.ListOpenItemsForKind(directory, sessionID, "", limit)
}

// ListOpenItemsForKind is ListOpenItemsFor with an optional kind filter pushed
// down into SQL. Filtering after the LIMIT would silently hide matching items
// when the newest `limit` open entries are all of another kind.
func (s *Store) ListOpenItemsForKind(directory string, sessionID SessionID, kind string, limit int) ([]*OpenItem, error) {
	query := `SELECT i.id, i.session_id, i.kind, i.content, i.status, i.time_created, i.time_updated, s.title
		 FROM session_item i
		 JOIN session s ON s.id = i.session_id
		 WHERE (s.directory = ?`
	args := []any{directory}
	if sessionID != "" {
		query += ` OR i.session_id = ?`
		args = append(args, sessionID)
	}
	query += `)
		   AND i.status = ?
		   AND s.session_type NOT IN ('note', 'index', 'search', 'callgraph')`
	args = append(args, ItemStatusOpen)
	if kind != "" {
		query += ` AND i.kind = ?`
		args = append(args, kind)
	}

	// i.id DESC breaks ties between items recorded in the same millisecond so the
	// rendered checklist (and therefore the L1 prefix) stays byte-stable across
	// steps — an unstable order would invalidate the KV cache every step.
	query += ` ORDER BY i.time_updated DESC, i.id DESC LIMIT ?`
	args = append(args, limit)

	rows, err := s.db.Query(query, args...)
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
	return items, rows.Err()
}

// ListDirItems returns items across the sessions of one directory, newest
// first, with the same scope as the open-items block injected into L1 — so
// task_summary(list) shows exactly the checklist the model sees there instead
// of only the current session's slice. Empty kind disables the kind filter;
// empty status disables the status filter.
func (s *Store) ListDirItems(directory, kind, status string, limit int) ([]*OpenItem, error) {
	query := `SELECT i.id, i.session_id, i.kind, i.content, i.status, i.time_created, i.time_updated, s.title
		 FROM session_item i
		 JOIN session s ON s.id = i.session_id
		 WHERE s.directory = ?
		   AND s.session_type NOT IN ('note', 'index', 'search', 'callgraph')`
	args := []any{directory}
	if kind != "" {
		query += ` AND i.kind = ?`
		args = append(args, kind)
	}
	if status != "" {
		query += ` AND i.status = ?`
		args = append(args, status)
	}
	// i.id DESC breaks ties between items recorded in the same millisecond so the
	// rendered checklist (and therefore the L1 prefix) stays byte-stable across
	// steps — an unstable order would invalidate the KV cache every step.
	query += ` ORDER BY i.time_updated DESC, i.id DESC LIMIT ?`
	args = append(args, limit)

	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, fmt.Errorf("list dir items: %w", err)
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
	return items, rows.Err()
}
