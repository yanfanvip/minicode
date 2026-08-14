package session

import (
	"encoding/json"
	"fmt"
	"log/slog"
)

// RecoverStuckResult summarizes orphan cleanup after a process restart.
type RecoverStuckResult struct {
	MessagesAborted int
	ToolsCancelled  int
}

// RecoverStuckMessages marks unfinished assistant turns and pending/running tool
// calls as aborted for one session. After a server restart nothing is actually
// running, so these DB leftovers otherwise keep the UI in a permanent busy state.
func (s *Store) RecoverStuckMessages(sessionID SessionID) (RecoverStuckResult, error) {
	var result RecoverStuckResult
	messages, err := s.GetMessages(sessionID, "", 200)
	if err != nil {
		return result, fmt.Errorf("recover stuck messages: %w", err)
	}

	abortedReason := "aborted"
	cancelledErr := "Request cancelled by user (server restarted or aborted)"

	for i := range messages {
		m := messages[i]
		cancelledTools := false

		for j := range m.Parts {
			part := &m.Parts[j]
			if part.Type != PartTool {
				continue
			}
			var toolData ToolPartData
			if err := json.Unmarshal(part.Data, &toolData); err != nil {
				continue
			}
			if toolData.State.Status != ToolPending && toolData.State.Status != ToolRunning {
				continue
			}
			toolData.State.Status = ToolError
			toolData.State.Error = &cancelledErr
			toolData.State.Time.End = Now()
			updatedData, err := json.Marshal(toolData)
			if err != nil {
				continue
			}
			part.Data = updatedData
			part.UpdatedAt = Now()
			if err := s.UpdatePart(part); err != nil {
				slog.Warn("recover stuck tool part", "session", sessionID, "part", part.ID, "err", err)
				continue
			}
			cancelledTools = true
			result.ToolsCancelled++
		}

		if m.Info.Role != RoleAssistant || m.Info.Error != nil {
			continue
		}
		if m.Info.Finish != nil && !cancelledTools {
			continue
		}
		if m.Info.Finish != nil && *m.Info.Finish == abortedReason && !cancelledTools {
			continue
		}
		m.Info.Finish = &abortedReason
		if err := s.UpdateMessage(&m.Info); err != nil {
			slog.Warn("recover stuck message", "session", sessionID, "message", m.Info.ID, "err", err)
			continue
		}
		result.MessagesAborted++
	}

	return result, nil
}

// RecoverAllStuckMessages heals orphan agent state across every session in a directory.
func (s *Store) RecoverAllStuckMessages(directory string) (RecoverStuckResult, error) {
	sessions, err := s.ListAll(directory)
	if err != nil {
		return RecoverStuckResult{}, err
	}
	var total RecoverStuckResult
	for _, sess := range sessions {
		got, err := s.RecoverStuckMessages(sess.ID)
		if err != nil {
			slog.Warn("recover stuck session messages", "session", sess.ID, "err", err)
			continue
		}
		total.MessagesAborted += got.MessagesAborted
		total.ToolsCancelled += got.ToolsCancelled
	}
	return total, nil
}
