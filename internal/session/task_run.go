package session

import (
	"database/sql"
	"errors"
	"fmt"

	"github.com/prasenjeet-symon/minicode/internal/id"
)

// Task run statuses. A run is created when an agent loop starts; the agent
// marks it done via task_summary(action=finish) at the end of the task. A run
// still open when the loop exits (model emitted an early stop mid-task, abort,
// crash) is closed as unfinished — the presence of a done marker is what tells
// the next run apart from a cleanly finished task.
const (
	TaskRunRunning   = "running"
	TaskRunDone      = "done"
	TaskRunUnfinished = "unfinished"
)

// TaskRunResumeWindowMs is how long an unfinished run stays resumable: older
// runs are stale context and are not summarized into the next turn.
const TaskRunResumeWindowMs = int64(3 * 24 * 60 * 60 * 1000)

// TaskRun is one agent loop run (one turn of work on a task). Persisted so an
// interrupted run — one that ended without the done marker — can be detected
// and its context summarized into the next run to chain the work together.
type TaskRun struct {
	ID             string    `json:"id"`
	SessionID      SessionID `json:"sessionId"`
	StartMessageID string    `json:"startMessageId"`
	EndMessageID   string    `json:"endMessageId"`
	Status         string    `json:"status"`
	Summary        string    `json:"summary,omitempty"`
	CreatedAt      int64     `json:"createdAt"`
	UpdatedAt      int64     `json:"updatedAt"`
}

// TaskRunWithSession pairs a run with its session title so a run carried over
// from another session shows its origin when injected.
type TaskRunWithSession struct {
	TaskRun
	SessionTitle string `json:"sessionTitle"`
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
	_, err := s.db.Exec(
		`INSERT INTO task_run (id, session_id, start_message_id, end_message_id, status, summary, time_created, time_updated)
		 VALUES (?, ?, ?, '', ?, '', ?, ?)`,
		run.ID, run.SessionID, run.StartMessageID, run.Status, run.CreatedAt, run.UpdatedAt,
	)
	if err != nil {
		return nil, fmt.Errorf("create task run: %w", err)
	}
	return run, nil
}

// FinishTaskRunByID marks one run done and stamps its end message.
func (s *Store) FinishTaskRunByID(runID, endMessageID string) error {
	_, err := s.db.Exec(
		`UPDATE task_run SET status = ?, end_message_id = ?, time_updated = ? WHERE id = ?`,
		TaskRunDone, endMessageID, Now(), runID,
	)
	if err != nil {
		return fmt.Errorf("finish task run: %w", err)
	}
	return nil
}

// FinishLatestTaskRun marks the newest non-done run of the session done —
// the task_summary(action=finish) write path. Reports whether a run was found.
func (s *Store) FinishLatestTaskRun(sessionID SessionID, endMessageID string) (bool, error) {
	res, err := s.db.Exec(
		`UPDATE task_run SET status = ?, end_message_id = ?, time_updated = ?
		 WHERE id = (SELECT id FROM task_run WHERE session_id = ? AND status != ? ORDER BY time_updated DESC LIMIT 1)`,
		TaskRunDone, endMessageID, Now(), sessionID, TaskRunDone,
	)
	if err != nil {
		return false, fmt.Errorf("finish latest task run: %w", err)
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// CloseTaskRun closes a run that is still open when the loop exits. Runs
// already done are left untouched. Reports whether the run was closed as
// unfinished (i.e. the task ended without its done marker).
func (s *Store) CloseTaskRun(runID, endMessageID string) (bool, error) {
	res, err := s.db.Exec(
		`UPDATE task_run SET status = ?, end_message_id = ?, time_updated = ?
		 WHERE id = ? AND status != ?`,
		TaskRunUnfinished, endMessageID, Now(), runID, TaskRunDone,
	)
	if err != nil {
		return false, fmt.Errorf("close task run: %w", err)
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// SaveTaskRunSummary caches the resume summary on the run so the interrupted
// context is only summarized once across later runs.
func (s *Store) SaveTaskRunSummary(runID, summary string) error {
	_, err := s.db.Exec(
		`UPDATE task_run SET summary = ?, time_updated = time_updated WHERE id = ?`,
		summary, runID,
	)
	if err != nil {
		return fmt.Errorf("save task run summary: %w", err)
	}
	return nil
}

// GetTaskRun returns one run by id, or nil when missing.
func (s *Store) GetTaskRun(runID string) (*TaskRun, error) {
	row := s.db.QueryRow(
		`SELECT id, session_id, start_message_id, end_message_id, status, summary, time_created, time_updated
		 FROM task_run WHERE id = ?`,
		runID,
	)
	return scanTaskRun(row)
}

// GetLatestTaskRun returns the newest run of the session, or nil when none.
func (s *Store) GetLatestTaskRun(sessionID SessionID) (*TaskRun, error) {
	row := s.db.QueryRow(
		`SELECT id, session_id, start_message_id, end_message_id, status, summary, time_created, time_updated
		 FROM task_run WHERE session_id = ? ORDER BY time_updated DESC LIMIT 1`,
		sessionID,
	)
	return scanTaskRun(row)
}

// GetPreviousUnfinishedTaskRun returns the newest non-done run of the session
// created before the current run — the interrupted previous turn to resume.
// Runs outside the resume window (older than 3 days) are dropped as stale.
func (s *Store) GetPreviousUnfinishedTaskRun(sessionID SessionID, currentRunID string) (*TaskRun, error) {
	row := s.db.QueryRow(
		`SELECT id, session_id, start_message_id, end_message_id, status, summary, time_created, time_updated
		 FROM task_run
		 WHERE session_id = ? AND status != ? AND id != ? AND time_updated >= ?
		 ORDER BY time_updated DESC LIMIT 1`,
		sessionID, TaskRunDone, currentRunID, Now()-TaskRunResumeWindowMs,
	)
	return scanTaskRun(row)
}

// GetUnfinishedTaskRunInDir returns the newest non-done run of ANOTHER session
// in the same directory (task-type sessions only), within the resume window.
// This is the cross-session continuation: a task cut short in one session is
// picked up by the next session in the same workspace.
func (s *Store) GetUnfinishedTaskRunInDir(directory string, excludeSession SessionID) (*TaskRunWithSession, error) {
	row := s.db.QueryRow(
		`SELECT r.id, r.session_id, r.start_message_id, r.end_message_id, r.status, r.summary,
		        r.time_created, r.time_updated, s.title
		 FROM task_run r
		 JOIN session s ON s.id = r.session_id
		 WHERE s.directory = ?
		   AND r.session_id != ?
		   AND r.status != ?
		   AND r.time_updated >= ?
		   AND s.session_type NOT IN ('note', 'index', 'search', 'callgraph')
		 ORDER BY r.time_updated DESC LIMIT 1`,
		directory, excludeSession, TaskRunDone, Now()-TaskRunResumeWindowMs,
	)
	var r TaskRunWithSession
	err := row.Scan(&r.ID, &r.SessionID, &r.StartMessageID, &r.EndMessageID, &r.Status, &r.Summary,
		&r.CreatedAt, &r.UpdatedAt, &r.SessionTitle)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get unfinished task run in dir: %w", err)
	}
	return &r, nil
}

// scanTaskRun scans one task_run row; no row is the normal case and returns nil.
func scanTaskRun(row *sql.Row) (*TaskRun, error) {
	var r TaskRun
	err := row.Scan(&r.ID, &r.SessionID, &r.StartMessageID, &r.EndMessageID, &r.Status, &r.Summary,
		&r.CreatedAt, &r.UpdatedAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &r, nil
}
