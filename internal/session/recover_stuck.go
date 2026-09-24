package session

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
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
			// 对 ask_user tool 做特殊处理：模拟自动选择推荐项，
			// 避免用户看到 "Request cancelled by user" 错误
			if toolData.Tool == "ask_user" {
				toolData.State.Status = ToolCompleted
				toolData.State.Error = nil
				output := recoverAskUserOutput(toolData.State.Input)
				toolData.State.Output = &output
			} else {
				toolData.State.Status = ToolError
				toolData.State.Error = &cancelledErr
			}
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

// recoverAskUserOutput parses ask_user input and returns a synthetic output
// string as if the recommended option was automatically selected on timeout.
func recoverAskUserOutput(input json.RawMessage) string {
	type askUserInput struct {
		Question    string   `json:"question"`
		Options     []string `json:"options"`
		Recommended int      `json:"recommended"`
	}
	var args askUserInput
	if err := json.Unmarshal(input, &args); err != nil || len(args.Options) == 0 {
		return "服务器重启，已自动跳过此决策。"
	}
	idx := args.Recommended
	if idx < 0 || idx >= len(args.Options) {
		idx = 0
	}
	chosen := args.Options[idx]
	label := chosen
	// 解析 "id: Label - Desc" 或 "id: Label" 格式
	if parts := strings.SplitN(chosen, ":", 2); len(parts) == 2 {
		label = strings.TrimSpace(parts[1])
		if dashIdx := strings.Index(label, " - "); dashIdx >= 0 {
			label = strings.TrimSpace(label[:dashIdx])
		}
	}
	var out strings.Builder
	fmt.Fprintf(&out, "选定方案: %s\n", label)
	fmt.Fprintf(&out, "\n（服务器重启，已自动采用推荐项）\n")
	fmt.Fprintf(&out, "\n问题: %s\n请按选定方案继续执行。", args.Question)
	return out.String()
}

// RecoverAllStuckMessages heals orphan agent state across every session in a directory.
//
// Only sessions with an actual recovery candidate are loaded in full: RecoverStuckMessages
// is a no-op for any session with no assistant message missing its Finish and no tool part
// left pending/running (that's the only state it ever acts on — see its body), so a cheap
// SQL pre-filter that finds just those candidate session IDs skips the expensive
// GetMessages(200)+parts load for every unaffected session in the directory.
func (s *Store) RecoverAllStuckMessages(directory string) (RecoverStuckResult, error) {
	sessionIDs, err := s.stuckCandidateSessionIDs(directory)
	if err != nil {
		return RecoverStuckResult{}, err
	}
	var total RecoverStuckResult
	for _, sessionID := range sessionIDs {
		got, err := s.RecoverStuckMessages(sessionID)
		if err != nil {
			slog.Warn("recover stuck session messages", "session", sessionID, "err", err)
			continue
		}
		total.MessagesAborted += got.MessagesAborted
		total.ToolsCancelled += got.ToolsCancelled
	}
	return total, nil
}

// stuckCandidateSessionIDs returns the sessions in directory that have at least one
// assistant message with no Finish yet, or one tool part still pending/running — the
// only two conditions RecoverStuckMessages ever acts on.
func (s *Store) stuckCandidateSessionIDs(directory string) ([]SessionID, error) {
	rows, err := s.db.Query(
		`SELECT s.id FROM session s
		 WHERE s.directory = ?
		 AND (
		   EXISTS (
		     SELECT 1 FROM part p
		     WHERE p.session_id = s.id
		       AND json_extract(p.data, '$.type') = 'tool'
		       AND json_extract(p.data, '$.data.state.status') IN ('pending', 'running')
		   )
		   OR EXISTS (
		     SELECT 1 FROM message m
		     WHERE m.session_id = s.id
		       AND json_extract(m.data, '$.role') = 'assistant'
		       AND json_extract(m.data, '$.finish') IS NULL
		   )
		 )`,
		directory,
	)
	if err != nil {
		return nil, fmt.Errorf("stuck candidate sessions: %w", err)
	}
	defer rows.Close()

	var ids []SessionID
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		ids = append(ids, SessionID(id))
	}
	return ids, rows.Err()
}
