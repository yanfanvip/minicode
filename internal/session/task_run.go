package session

import (
	"database/sql"
	"errors"
	"fmt"

	"github.com/prasenjeet-symon/minicode/internal/id"
)

// Task run statuses. A run is created when an agent loop starts and closed
// when the loop exits — there is no completion marker the model has to write;
// the run is only a record of one turn of work.
const (
	TaskRunRunning = "running"
	TaskRunClosed  = "closed"
)

// TaskRunSummaryWindowMs is how far back the "previous session" lookup goes:
// sessions idle longer than this are stale context and are not summarized
// into a new conversation.
const TaskRunSummaryWindowMs = int64(3 * 24 * 60 * 60 * 1000)

// TaskRun is one agent loop run (one turn of work on a task). Persisted so a
// new conversation can tell which session was last active in the same
// directory and summarize its content (first turn only).
type TaskRun struct {
	ID             string    `json:"id"`
	SessionID      SessionID `json:"sessionId"`
	StartMessageID string    `json:"startMessageId"`
	EndMessageID   string    `json:"endMessageId"`
	Status         string    `json:"status"`
	CreatedAt      int64     `json:"createdAt"`
	UpdatedAt      int64     `json:"updatedAt"`
}

// PreviousSession is the most recently active other session in the same
// directory (task-type sessions only), within the summary window. A new
// conversation summarizes its content on the first turn.
type PreviousSession struct {
	SessionID   SessionID `json:"sessionId"`
	Title       string    `json:"title"`
	TimeUpdated int64     `json:"timeUpdated"`
}

// CreateTaskRun records the start of a new run for a session.
func (s *Store) CreateTaskRun(sessionID SessionID, startMessageID string) (*TaskRun, error) {
	now := Now()
	run := &TaskRun{
		ID:             id.NewTaskRunID(),
		SessionID:      sessionID,
		StartMessageID: startMessageID,
		Status:         TaskRunRunning,
		CreatedAt:      now,
		UpdatedAt:      now,
	}
	_, err := s.db.ExecBusy(
		`INSERT INTO task_run (id, session_id, start_message_id, end_message_id, status, summary, time_created, time_updated)
		 VALUES (?, ?, ?, ?, ?, '', ?, ?)`,
		run.ID, run.SessionID, run.StartMessageID, run.EndMessageID, run.Status, run.CreatedAt, run.UpdatedAt,
	)
	if err != nil {
		return nil, fmt.Errorf("create task run: %w", err)
	}
	return run, nil
}

// CloseTaskRun closes a run that is still open when the loop exits (normal
// end, abort or crash all land here). Runs already closed are left untouched.
func (s *Store) CloseTaskRun(runID, endMessageID string) (bool, error) {
	res, err := s.db.ExecBusy(
		`UPDATE task_run SET status = ?, end_message_id = ?, time_updated = ?
		 WHERE id = ? AND status != ?`,
		TaskRunClosed, endMessageID, Now(), runID, TaskRunClosed,
	)
	if err != nil {
		return false, fmt.Errorf("close task run: %w", err)
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// CountTaskRuns reports how many runs exist for a session. One (the run just
// created) means the current turn is the conversation's first — the turn that
// carries the previous-session summary.
func (s *Store) CountTaskRuns(sessionID SessionID) (int, error) {
	var n int
	err := s.db.QueryRow(`SELECT COUNT(*) FROM task_run WHERE session_id = ?`, sessionID).Scan(&n)
	if err != nil {
		return 0, fmt.Errorf("count task runs: %w", err)
	}
	return n, nil
}

// GetPreviousSessionInDir returns the most recently active OTHER session in
// the same directory (task-type sessions only), within TaskRunSummaryWindowMs.
// This is the "last conversation" a new conversation summarizes on its first
// turn.
func (s *Store) GetPreviousSessionInDir(directory string, excludeSession SessionID) (*PreviousSession, error) {
	row := s.db.QueryRow(
		`SELECT s.id, s.title, s.time_updated
		 FROM session s
		 WHERE s.directory = ?
		   AND s.id != ?
		   AND s.time_updated >= ?
		   AND s.session_type NOT IN ('note', 'index', 'search', 'callgraph')
		 ORDER BY s.time_updated DESC LIMIT 1`,
		directory, excludeSession, Now()-TaskRunSummaryWindowMs,
	)
	var p PreviousSession
	err := row.Scan(&p.SessionID, &p.Title, &p.TimeUpdated)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get previous session in dir: %w", err)
	}
	return &p, nil
}

// GetTaskRun returns one run by id, or nil when missing.
func (s *Store) GetTaskRun(runID string) (*TaskRun, error) {
	row := s.db.QueryRow(
		`SELECT id, session_id, start_message_id, end_message_id, status, time_created, time_updated
		 FROM task_run WHERE id = ?`,
		runID,
	)
	return scanTaskRun(row)
}

// GetLatestTaskRun returns the newest run of the session, or nil when none.
func (s *Store) GetLatestTaskRun(sessionID SessionID) (*TaskRun, error) {
	row := s.db.QueryRow(
		`SELECT id, session_id, start_message_id, end_message_id, status, time_created, time_updated
		 FROM task_run WHERE session_id = ? ORDER BY time_updated DESC LIMIT 1`,
		sessionID,
	)
	return scanTaskRun(row)
}

// scanTaskRun scans one task_run row; no row is the normal case and returns nil.
func scanTaskRun(row *sql.Row) (*TaskRun, error) {
	var r TaskRun
	err := row.Scan(&r.ID, &r.SessionID, &r.StartMessageID, &r.EndMessageID, &r.Status,
		&r.CreatedAt, &r.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &r, nil
}
