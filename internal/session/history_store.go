package session

import (
	"database/sql"
	"fmt"

	"github.com/prasenjeet-symon/minicode/internal/db"
)

// DefaultTaskSummaryRelevance is the cosine-similarity floor for injecting
// cross-session task summaries. Below it, nothing is injected.
const DefaultTaskSummaryRelevance = 0.25

// HistoryConfig holds cross-session history disclosure settings stored in the
// global config DB: whether new turns carry historical context at all (task
// summaries, open items, fallback history) and the task-summary relevance
// threshold.
type HistoryConfig struct {
	CarryHistory          bool    `json:"carryHistory"`
	TaskSummaryThreshold  float64 `json:"taskSummaryThreshold"`
	UpdatedAt             int64   `json:"updatedAt"`
}

// DefaultHistoryConfig returns the disclosure defaults (everything on).
func DefaultHistoryConfig() *HistoryConfig {
	return &HistoryConfig{
		CarryHistory:         true,
		TaskSummaryThreshold: DefaultTaskSummaryRelevance,
	}
}

// GetHistoryConfig returns the stored history config. Missing row or empty
// database yields the defaults.
func GetHistoryConfig(database *db.DB) (*HistoryConfig, error) {
	if database == nil {
		return DefaultHistoryConfig(), nil
	}
	var c HistoryConfig
	var carry int
	var updated int64
	err := database.QueryRow(`
		SELECT carry_history, task_summary_threshold, time_updated
		FROM history_config WHERE id = 1
	`).Scan(&carry, &c.TaskSummaryThreshold, &updated)
	if err == sql.ErrNoRows {
		return DefaultHistoryConfig(), nil
	}
	if err != nil {
		return nil, fmt.Errorf("get history config: %w", err)
	}
	c.CarryHistory = carry != 0
	if c.TaskSummaryThreshold <= 0 || c.TaskSummaryThreshold > 1 {
		c.TaskSummaryThreshold = DefaultTaskSummaryRelevance
	}
	c.UpdatedAt = updated
	return &c, nil
}

// SetHistoryConfig upserts the history config row (id is always 1).
func SetHistoryConfig(database *db.DB, c *HistoryConfig) error {
	if database == nil {
		return fmt.Errorf("set history config: no database")
	}
	if c.TaskSummaryThreshold <= 0 || c.TaskSummaryThreshold > 1 {
		c.TaskSummaryThreshold = DefaultTaskSummaryRelevance
	}
	carry := 0
	if c.CarryHistory {
		carry = 1
	}
	_, err := database.Exec(`
		INSERT INTO history_config (id, carry_history, task_summary_threshold, time_updated)
		VALUES (1, ?, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			carry_history = excluded.carry_history,
			task_summary_threshold = excluded.task_summary_threshold,
			time_updated = excluded.time_updated
	`, carry, c.TaskSummaryThreshold, Now())
	if err != nil {
		return fmt.Errorf("set history config: %w", err)
	}
	return nil
}
