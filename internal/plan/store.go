package plan

import (
	"database/sql"
	"fmt"

	"github.com/prasenjeet-symon/minicode/internal/db"
)

// Store provides persistence operations for Plan entities.
type Store struct {
	db *db.DB
}

// NewStore creates a new Plan store backed by the given database.
func NewStore(database *db.DB) *Store {
	return &Store{db: database}
}

const planSelectCols = `id, session_id, project_id, directory, title, status, model, reasoning_mode, draft_content, compaction_summary, breakdown_status, breakdown_warnings, integration_merge_error, archived_at, time_created, time_updated`

func scanPlan(row interface{ Scan(...any) error }) (*Plan, error) {
	var p Plan
	err := row.Scan(&p.ID, &p.SessionID, &p.ProjectID, &p.Directory, &p.Title, &p.Status, &p.Model, &p.ReasoningMode, &p.DraftContent, &p.CompactionSummary, &p.BreakdownStatus, &p.BreakdownWarnings, &p.IntegrationMergeError, &p.ArchivedAt, &p.CreatedAt, &p.UpdatedAt)
	if err != nil {
		return nil, err
	}
	Decorate(&p)
	return &p, nil
}

// Create inserts a new plan into the database.
func (s *Store) Create(plan *Plan) error {
	_, err := s.db.Exec(
		`INSERT INTO plan (id, session_id, project_id, directory, title, status, model, reasoning_mode, draft_content, compaction_summary, breakdown_status, breakdown_warnings, integration_merge_error, archived_at, time_created, time_updated)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		plan.ID, plan.SessionID, plan.ProjectID, plan.Directory, plan.Title, plan.Status, plan.Model, plan.ReasoningMode, plan.DraftContent, plan.CompactionSummary, plan.BreakdownStatus, plan.BreakdownWarnings, plan.IntegrationMergeError, plan.ArchivedAt, plan.CreatedAt, plan.UpdatedAt,
	)
	return err
}

// Get retrieves a plan by ID. Returns nil if not found.
func (s *Store) Get(id string) (*Plan, error) {
	row := s.db.QueryRow(`SELECT `+planSelectCols+` FROM plan WHERE id = ?`, id)
	p, err := scanPlan(row)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get plan: %w", err)
	}
	return p, nil
}

// GetBySessionID retrieves the plan bound to a planning session.
func (s *Store) GetBySessionID(sessionID string) (*Plan, error) {
	row := s.db.QueryRow(`SELECT `+planSelectCols+` FROM plan WHERE session_id = ?`, sessionID)
	p, err := scanPlan(row)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get plan by session: %w", err)
	}
	return p, nil
}

// List returns all plans for a given directory, ordered by most recently updated.
func (s *Store) List(directory string) ([]*Plan, error) {
	rows, err := s.db.Query(
		`SELECT `+planSelectCols+` FROM plan WHERE directory = ? ORDER BY time_updated DESC`, directory,
	)
	if err != nil {
		return nil, fmt.Errorf("list plans: %w", err)
	}
	defer rows.Close()

	var plans []*Plan
	for rows.Next() {
		p, err := scanPlan(rows)
		if err != nil {
			return nil, err
		}
		plans = append(plans, p)
	}
	return plans, nil
}

// Update modifies a plan's mutable fields.
func (s *Store) Update(plan *Plan) error {
	_, err := s.db.Exec(
		`UPDATE plan SET title = ?, model = ?, reasoning_mode = ?, status = ?, draft_content = ?, compaction_summary = ?, breakdown_status = ?, breakdown_warnings = ?, integration_merge_error = ?, archived_at = ?, time_updated = ? WHERE id = ?`,
		plan.Title, plan.Model, plan.ReasoningMode, plan.Status, plan.DraftContent, plan.CompactionSummary, plan.BreakdownStatus, plan.BreakdownWarnings, plan.IntegrationMergeError, plan.ArchivedAt, plan.UpdatedAt, plan.ID,
	)
	return err
}

// FailStuckBreakdowns marks every plan whose breakdown was interrupted mid-flight
// as failed. Called on workspace open after a server restart/crash.
func (s *Store) FailStuckBreakdowns() (int, error) {
	now := Now()
	res, err := s.db.Exec(
		`UPDATE plan SET breakdown_status = ?, time_updated = ? WHERE breakdown_status = ?`,
		BreakdownFailed, now, BreakdownInProgress,
	)
	if err != nil {
		return 0, fmt.Errorf("fail stuck breakdowns: %w", err)
	}
	n, _ := res.RowsAffected()
	return int(n), nil
}

// Lock sets a plan's status to "locked", preventing further modifications.
func (s *Store) Lock(id string) error {
	plan, err := s.Get(id)
	if err != nil {
		return fmt.Errorf("lock plan: %w", err)
	}
	if plan == nil {
		return fmt.Errorf("lock plan: not found")
	}
	if plan.Status == StatusLocked {
		return fmt.Errorf("plan is already locked")
	}

	plan.Status = StatusLocked
	plan.UpdatedAt = now()
	return s.Update(plan)
}

// Archive marks a plan as archived by setting archived_at and time_updated to the current timestamp.
func (s *Store) Archive(id string) error {
	now := Now()
	_, err := s.db.Exec(
		`UPDATE plan SET archived_at = ?, time_updated = ? WHERE id = ?`,
		now, now, id,
	)
	return err
}

// Delete removes a plan by ID.
func (s *Store) Delete(id string) error {
	_, err := s.db.Exec(`DELETE FROM plan WHERE id = ?`, id)
	return err
}

// ListArchived returns all archived plans for a given directory (status = locked AND archived_at > 0).
func (s *Store) ListArchived(directory string) ([]*Plan, error) {
	rows, err := s.db.Query(
		`SELECT `+planSelectCols+` FROM plan WHERE directory = ? AND status = ? AND archived_at > 0 ORDER BY time_updated DESC`,
		directory, StatusLocked,
	)
	if err != nil {
		return nil, fmt.Errorf("list archived plans: %w", err)
	}
	defer rows.Close()

	var plans []*Plan
	for rows.Next() {
		p, err := scanPlan(rows)
		if err != nil {
			return nil, err
		}
		plans = append(plans, p)
	}
	return plans, nil
}
