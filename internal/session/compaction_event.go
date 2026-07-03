package session

import (
	"fmt"

	"github.com/prasenjeet-symon/minicode/internal/id"
)

// CompactionEvent records one context compaction pass for monitoring.
type CompactionEvent struct {
	ID             id.CompactionEventID `json:"id"`
	SessionID      SessionID            `json:"sessionId"`
	Reason         string               `json:"reason"`
	TokensBefore   int                  `json:"tokensBefore"`
	TokensAfter    int                  `json:"tokensAfter"`
	MessagesBefore int                  `json:"messagesBefore"`
	MessagesAfter  int                  `json:"messagesAfter"`
	CreatedAt      int64                `json:"timestamp"`
}

// RecordCompactionEvent persists a compaction event for the monitoring page.
func (s *Store) RecordCompactionEvent(ev *CompactionEvent) error {
	if ev.ID == "" {
		ev.ID = id.NewCompactionEventID()
	}
	if ev.CreatedAt == 0 {
		ev.CreatedAt = Now()
	}
	_, err := s.db.Exec(
		`INSERT INTO compaction_event (id, session_id, reason, tokens_before, tokens_after, messages_before, messages_after, time_created)
		 VALUES (?, ?, ?, ?, ?, ?, ?, ?)`,
		ev.ID, ev.SessionID, ev.Reason, ev.TokensBefore, ev.TokensAfter, ev.MessagesBefore, ev.MessagesAfter, ev.CreatedAt,
	)
	if err != nil {
		return fmt.Errorf("record compaction event: %w", err)
	}
	return nil
}

// ListCompactionEvents returns compaction events for sessions in a directory,
// optionally filtered by created_at >= cutoffTime (0 = no filter).
func (s *Store) ListCompactionEvents(directory string, cutoffTime int64) ([]*CompactionEvent, error) {
	query := `
		SELECT ce.id, ce.session_id, ce.reason, ce.tokens_before, ce.tokens_after,
		       ce.messages_before, ce.messages_after, ce.time_created
		FROM compaction_event ce
		JOIN session s ON s.id = ce.session_id
		WHERE s.directory = ?`
	args := []any{directory}
	if cutoffTime > 0 {
		query += ` AND ce.time_created >= ?`
		args = append(args, cutoffTime)
	}
	query += ` ORDER BY ce.time_created DESC`

	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, fmt.Errorf("list compaction events: %w", err)
	}
	defer rows.Close()

	var events []*CompactionEvent
	for rows.Next() {
		var ev CompactionEvent
		if err := rows.Scan(
			&ev.ID, &ev.SessionID, &ev.Reason, &ev.TokensBefore, &ev.TokensAfter,
			&ev.MessagesBefore, &ev.MessagesAfter, &ev.CreatedAt,
		); err != nil {
			return nil, err
		}
		events = append(events, &ev)
	}
	return events, nil
}
