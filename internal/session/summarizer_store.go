package session

import (
	"database/sql"
	"fmt"
	"strings"

	"github.com/prasenjeet-symon/minicode/internal/db"
)

// SummarizerConfig selects the model used for background summarization work
// (context compaction summaries, fallback history summaries, long-reasoning
// summaries). Empty ModelID means automatic heuristic selection.
type SummarizerConfig struct {
	ModelID   string `json:"modelId"`
	UpdatedAt int64  `json:"updatedAt"`
}

// GetSummarizerConfig returns the stored summarizer model selection. Missing
// row or empty database yields the defaults (automatic selection).
func GetSummarizerConfig(database *db.DB) (*SummarizerConfig, error) {
	if database == nil {
		return &SummarizerConfig{}, nil
	}
	var c SummarizerConfig
	var updated int64
	err := database.QueryRow(`
		SELECT model_id, time_updated FROM summarizer_config WHERE id = 1
	`).Scan(&c.ModelID, &updated)
	if err == sql.ErrNoRows {
		return &SummarizerConfig{}, nil
	}
	if err != nil {
		return nil, fmt.Errorf("get summarizer config: %w", err)
	}
	c.ModelID = strings.TrimSpace(c.ModelID)
	c.UpdatedAt = updated
	return &c, nil
}

// SetSummarizerConfig upserts the summarizer model selection (id is always 1).
// An empty ModelID restores automatic selection.
func SetSummarizerConfig(database *db.DB, c *SummarizerConfig) error {
	if database == nil {
		return fmt.Errorf("set summarizer config: no database")
	}
	modelID := strings.TrimSpace(c.ModelID)
	_, err := database.Exec(`
		INSERT INTO summarizer_config (id, model_id, time_updated) VALUES (1, ?, ?)
		ON CONFLICT(id) DO UPDATE SET
			model_id = excluded.model_id,
			time_updated = excluded.time_updated
	`, modelID, Now())
	if err != nil {
		return fmt.Errorf("set summarizer config: %w", err)
	}
	c.ModelID = modelID
	return nil
}
