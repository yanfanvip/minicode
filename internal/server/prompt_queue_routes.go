package server

import (
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"path/filepath"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/prasenjeet-symon/minicode/internal/debuglog"
	"github.com/prasenjeet-symon/minicode/internal/memory"
	"github.com/prasenjeet-symon/minicode/internal/paths"
	"github.com/prasenjeet-symon/minicode/internal/session"
)

func (s *Server) handleListPromptQueue(w http.ResponseWriter, r *http.Request) {
	sessionID := session.SessionID(chi.URLParam(r, "sessionID"))
	ws, ok := s.requestWorkspaceForSession(w, r, sessionID)
	if !ok {
		return
	}
	items, err := ws.Store.ListPromptQueue(sessionID)
	if err != nil {
		slog.Error("list prompt queue", "err", err)
		http.Error(w, "failed to list queue", http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, items)
}

func (s *Server) handleEnqueuePrompt(w http.ResponseWriter, r *http.Request) {
	sessionID := session.SessionID(chi.URLParam(r, "sessionID"))
	ws, ok := s.requestWorkspaceForSession(w, r, sessionID)
	if !ok {
		return
	}

	var input struct {
		Content        string                `json:"content"`
		Agent          string                `json:"agent,omitempty"`
		Model          string                `json:"model,omitempty"`
		ViewportWidth  int                   `json:"viewportWidth,omitempty"`
		ViewportHeight int                   `json:"viewportHeight,omitempty"`
		ReasoningMode  string                `json:"reasoningMode,omitempty"`
		Files          []session.FilePartData `json:"files,omitempty"`
	}
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		http.Error(w, "invalid request body", http.StatusBadRequest)
		return
	}
	content := strings.TrimSpace(input.Content)
	if content == "" && len(input.Files) == 0 {
		http.Error(w, "content is required", http.StatusBadRequest)
		return
	}

	agentName := strings.TrimSpace(input.Agent)
	if agentName == "" {
		agentName = "build"
	}
	if agentName != "build" {
		http.Error(w, "prompt queue is only supported for agent mode (build)", http.StatusBadRequest)
		return
	}

	sess, err := ws.Store.Get(sessionID)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if sess == nil {
		sess, err = s.ensureSession(ws, ensureSessionOpts{
			ID:          sessionID,
			Directory:   ws.Dir,
			Model:       input.Model,
			SessionType: agentName,
			Title:       "新会话",
		})
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
	}

	if input.Model != "" && sess.Model != input.Model {
		sess.Model = input.Model
		sess.UpdatedAt = session.Now()
		_ = ws.Store.Update(sess)
	}
	if agentName != sess.SessionType {
		sess.SessionType = agentName
		sess.UpdatedAt = session.Now()
		_ = ws.Store.Update(sess)
	}

	s.mu.Lock()
	_, running := s.running[sessionID]
	s.mu.Unlock()

	// Idle: execute immediately (same as /prompt), do not accumulate.
	if !running {
		if err := s.submitUserPrompt(ws, sessionID, content, agentName, input.Model, input.ViewportWidth, input.ViewportHeight, input.ReasoningMode, input.Files); err != nil {
			slog.Error("submit queued prompt while idle", "err", err)
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{
			"queued": false,
			"items":  []*session.PromptQueueItem{},
		})
		return
	}

	item := &session.PromptQueueItem{
		SessionID:      sessionID,
		Content:        content,
		Agent:          agentName,
		Model:          input.Model,
		ReasoningMode:  input.ReasoningMode,
		ViewportWidth:  input.ViewportWidth,
		ViewportHeight: input.ViewportHeight,
		Files:          input.Files,
	}
	if err := ws.Store.EnqueuePrompt(item); err != nil {
		slog.Error("enqueue prompt", "err", err)
		http.Error(w, "failed to enqueue", http.StatusInternalServerError)
		return
	}
	s.publishPromptQueueUpdated(sessionID)
	items, _ := ws.Store.ListPromptQueue(sessionID)
	writeJSON(w, http.StatusOK, map[string]any{
		"queued": true,
		"item":   item,
		"items":  items,
	})
}

func (s *Server) handleUpdatePromptQueueItem(w http.ResponseWriter, r *http.Request) {
	sessionID := session.SessionID(chi.URLParam(r, "sessionID"))
	itemID := session.PromptQueueID(chi.URLParam(r, "itemID"))
	ws, ok := s.requestWorkspaceForSession(w, r, sessionID)
	if !ok {
		return
	}
	var input struct {
		Content string `json:"content"`
	}
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		http.Error(w, "invalid request body", http.StatusBadRequest)
		return
	}
	content := strings.TrimSpace(input.Content)
	if content == "" {
		http.Error(w, "content is required", http.StatusBadRequest)
		return
	}
	if err := ws.Store.UpdatePromptQueueContent(sessionID, itemID, content); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			http.Error(w, "queue item not found", http.StatusNotFound)
			return
		}
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	s.publishPromptQueueUpdated(sessionID)
	item, err := ws.Store.GetPromptQueueItem(sessionID, itemID)
	if err != nil || item == nil {
		http.Error(w, "queue item not found", http.StatusNotFound)
		return
	}
	writeJSON(w, http.StatusOK, item)
}

func (s *Server) handleDeletePromptQueueItem(w http.ResponseWriter, r *http.Request) {
	sessionID := session.SessionID(chi.URLParam(r, "sessionID"))
	itemID := session.PromptQueueID(chi.URLParam(r, "itemID"))
	ws, ok := s.requestWorkspaceForSession(w, r, sessionID)
	if !ok {
		return
	}
	if err := ws.Store.DeletePromptQueueItem(sessionID, itemID); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	s.publishPromptQueueUpdated(sessionID)
	w.WriteHeader(http.StatusNoContent)
}

// handleSendNowPromptQueueItem aborts the current loop and immediately executes the selected queue item.
func (s *Server) handleSendNowPromptQueueItem(w http.ResponseWriter, r *http.Request) {
	sessionID := session.SessionID(chi.URLParam(r, "sessionID"))
	itemID := session.PromptQueueID(chi.URLParam(r, "itemID"))
	ws, ok := s.requestWorkspaceForSession(w, r, sessionID)
	if !ok {
		return
	}

	// Fetch the queue item first (before deletion) so we can return a clear error.
	item, err := ws.Store.GetPromptQueueItem(sessionID, itemID)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if item == nil {
		http.Error(w, "queue item not found", http.StatusNotFound)
		return
	}

	// --- Abort the current loop (mirrors handleAbortSession core logic) ---
	s.mu.Lock()
	cancel, running := s.running[sessionID]
	if running {
		delete(s.running, sessionID)
		delete(s.runningToken, sessionID)
		delete(s.runningDir, sessionID)
	}
	s.mu.Unlock()

	if running {
		cancel()
		slog.Info("send-now: aborted session", "session", sessionID)
	}
	if s.askUser != nil {
		s.askUser.CancelSession(string(sessionID))
	}

	// Mark the last unfinished assistant message as aborted and cancel in-progress tools.
	if messages, err := ws.Store.GetMessages(sessionID, "", 100); err == nil {
		abortedReason := "aborted"
		for i := len(messages) - 1; i >= 0; i-- {
			m := messages[i]
			if m.Info.Role == session.RoleAssistant && m.Info.Finish == nil && m.Info.Error == nil {
				m.Info.Finish = &abortedReason
				_ = ws.Store.UpdateMessage(&m.Info)
				s.bus.Publish("message.updated", &m.Info)
			}
			for pi := range m.Parts {
				part := &m.Parts[pi]
				if part.Type == session.PartTool {
					var toolData session.ToolPartData
					if err := json.Unmarshal(part.Data, &toolData); err == nil {
						if toolData.State.Status == session.ToolPending || toolData.State.Status == session.ToolRunning {
							cancelledErr := "Request cancelled by user"
							toolData.State.Status = session.ToolError
							toolData.State.Error = &cancelledErr
							toolData.State.Time.End = session.Now()
							updatedData, _ := json.Marshal(toolData)
							part.Data = updatedData
							part.UpdatedAt = session.Now()
							_ = ws.Store.UpdatePart(part)
							s.bus.Publish("message.part.updated", map[string]string{
								"sessionId": string(sessionID),
								"messageId": string(m.Info.ID),
								"partId":    string(part.ID),
							})
						}
					}
				}
			}
		}
	}

	// --- Remove the selected item from the queue and execute it ---
	if err := ws.Store.DeletePromptQueueItem(sessionID, item.ID); err != nil {
		slog.Error("send-now: delete queue item", "session", sessionID, "err", err)
		http.Error(w, "failed to remove item from queue", http.StatusInternalServerError)
		return
	}
	s.publishPromptQueueUpdated(sessionID)

	agent := item.Agent
	if agent == "" {
		agent = "build"
	}
	if err := s.submitUserPrompt(ws, sessionID, item.Content, agent, item.Model, item.ViewportWidth, item.ViewportHeight, item.ReasoningMode, item.Files); err != nil {
		slog.Error("send-now: submit prompt failed", "session", sessionID, "err", err)
		// Re-enqueue on failure so the item is not lost.
		item.ID = ""
		_ = ws.Store.EnqueuePrompt(item)
		s.publishPromptQueueUpdated(sessionID)
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	items, _ := ws.Store.ListPromptQueue(sessionID)
	writeJSON(w, http.StatusOK, map[string]any{
		"items": items,
	})
}

func (s *Server) publishPromptQueueUpdated(sessionID session.SessionID) {
	s.bus.Publish("prompt_queue.updated", map[string]string{
		"sessionId": string(sessionID),
	})
}

// submitUserPrompt creates the user message and starts a session loop (shared by /prompt and drain).
//
// Continuity: when the previous turn was interrupted (aborted by user or failed
// with an error), the task context is persisted into the agentic memory graph so
// the model can recall it on demand via memory_recall or through the L1 session
// summary — without modifying the user's message content.
func (s *Server) submitUserPrompt(ws *WorkspaceHandle, sessionID session.SessionID, content, agentName, model string, viewportWidth, viewportHeight int, reasoningMode string, files []session.FilePartData) error {
	// Detect /debug prefix: enable debug logging for this turn only.
	var dbgLogger *debuglog.Logger
	trimmed := strings.TrimSpace(content)
	if strings.HasPrefix(trimmed, "/debug") {
		// Strip "/debug" prefix (and any whitespace after it)
		content = strings.TrimSpace(trimmed[len("/debug"):])
		// Create debug log directory: <workspace>/.minicode/debug/<timestamp>/
		ts := time.Now().Format("20060102-150405")
		debugDir := filepath.Join(paths.StateRoot(ws.Dir), "debug", ts)
		var err error
		dbgLogger, err = debuglog.New(debugDir)
		if err != nil {
			slog.Warn("failed to create debug logger", "dir", debugDir, "err", err)
			dbgLogger = nil
		} else {
			slog.Info("debug mode enabled", "session", sessionID, "dir", debugDir)
			// Notify frontend
			s.bus.Publish("debug.enabled", map[string]string{
				"sessionId": string(sessionID),
				"dir":       debugDir,
			})
		}
	}

	sess, err := ws.Store.Get(sessionID)
	if err != nil {
		return err
	}
	if sess == nil {
		return sql.ErrNoRows
	}
	if model != "" && sess.Model != model {
		sess.Model = model
		sess.UpdatedAt = session.Now()
		_ = ws.Store.Update(sess)
	}
	if agentName != "" && agentName != sess.SessionType {
		sess.SessionType = agentName
		sess.UpdatedAt = session.Now()
		_ = ws.Store.Update(sess)
	}
	if sess.Title == "新会话" && strings.TrimSpace(content) != "" {
		// Set a preview title from the first 10 characters of user input.
		// LLM-based title generation will only happen after the agent loop
		// completes successfully (see regenerateTitleAfterLoop).
		preview := fallbackTitlePreview(content)
		sess.Title = preview
		sess.UpdatedAt = session.Now()
		_ = ws.Store.Update(sess)
		s.bus.Publish("session.updated", sess)
	}

	// If the previous turn was interrupted, persist the task context into agentic
	// memory so the model can recall it on demand (via memory_recall tool or L1
	// session summary) without modifying the user's message content.
	if ctxSummary := s.buildInterruptedContext(ws, sessionID); ctxSummary != "" {
		s.persistInterruptedContextToMemory(ws, sessionID, ctxSummary)
	}

	userMsg := &session.MessageInfo{
		ID:        session.NewMessageID(),
		SessionID: sessionID,
		Role:      session.RoleUser,
		Agent:     agentName,
		CreatedAt: session.Now(),
	}
	if err := ws.Store.CreateMessage(userMsg); err != nil {
		return err
	}
	now := session.Now()
	// Emit attachments (e.g. images) and the text as parts of ONE user message.
	// File parts come first so the attachment renders above the text, matching the
	// previous visual order while keeping image + text in a single message.
	addedFiles := 0
	for _, f := range files {
		if strings.TrimSpace(f.Data) == "" {
			continue
		}
		fd := f
		if fd.Size == 0 {
			if decoded, err := base64.StdEncoding.DecodeString(fd.Data); err == nil {
				fd.Size = len(decoded)
			}
		}
		fileData, _ := json.Marshal(fd)
		filePart := &session.Part{
			ID:        session.NewPartID(),
			MessageID: userMsg.ID,
			SessionID: sessionID,
			Type:      session.PartFile,
			Data:      fileData,
			CreatedAt: now,
			UpdatedAt: now,
		}
		if err := ws.Store.CreatePart(filePart); err != nil {
			return err
		}
		addedFiles++
	}
	// Text part — omitted when empty and the message already carries attachments.
	if strings.TrimSpace(content) != "" || addedFiles == 0 {
		textData, _ := json.Marshal(session.TextPartData{Text: content})
		userPart := &session.Part{
			ID:        session.NewPartID(),
			MessageID: userMsg.ID,
			SessionID: sessionID,
			Type:      session.PartText,
			Data:      textData,
			CreatedAt: now,
			UpdatedAt: now,
		}
		if err := ws.Store.CreatePart(userPart); err != nil {
			return err
		}
	}
	s.bus.Publish("message.updated", userMsg)
	s.startSessionLoopWithDebug(ws, sessionID, agentName, viewportWidth, viewportHeight, reasoningMode, nil, dbgLogger)
	return nil
}

// buildInterruptedContext inspects the most recent turn. If it was interrupted
// (last assistant message finished with "aborted" or "error") it returns a compact
// summary of the original task, completed tool calls, and any partial assistant
// output — so the model can resume the work. Returns "" when the session is
// idle/clean or the summary would be empty.
func (s *Server) buildInterruptedContext(ws *WorkspaceHandle, sessionID session.SessionID) string {
	messages, err := ws.Store.GetMessages(sessionID, "", 100)
	if err != nil || len(messages) == 0 {
		return ""
	}
	last := messages[len(messages)-1]
	if last.Info.Role != session.RoleAssistant || last.Info.Finish == nil {
		return ""
	}
	finish := *last.Info.Finish
	if finish != "aborted" && finish != "error" {
		return ""
	}

	var b strings.Builder
	b.WriteString("# 未完成任务上下文（上一次任务被中断，请从中断处继续，不要重新开始）\n")

	// Walk backwards to the start of the current turn (the last user text message).
	// Collect the original task instruction and everything after it.
	turnStart := -1
	for i := len(messages) - 1; i >= 0; i-- {
		if messages[i].Info.Role == session.RoleUser {
			for _, p := range messages[i].Parts {
				if p.Type == session.PartText {
					turnStart = i
					break
				}
			}
		}
		if turnStart >= 0 {
			break
		}
	}
	if turnStart < 0 {
		turnStart = 0
	}

	// Original task instruction (the user message that started the interrupted turn).
	for _, p := range messages[turnStart].Parts {
		if p.Type == session.PartText {
			var td session.TextPartData
			if json.Unmarshal(p.Data, &td) == nil && strings.TrimSpace(td.Text) != "" {
				b.WriteString("\n## 原始任务\n")
				b.WriteString(truncateForContext(td.Text, 2000))
				b.WriteString("\n")
			}
		}
	}

	// Tool call trace + partial assistant output from the interrupted turn.
	var toolCalls []string
	var partialText []string
	for i := turnStart; i < len(messages); i++ {
		m := messages[i]
		for _, p := range m.Parts {
			switch p.Type {
			case session.PartTool:
				var td session.ToolPartData
				if json.Unmarshal(p.Data, &td) == nil {
					line := td.Tool
					if td.State.Status == session.ToolCompleted || td.State.Status == session.ToolError {
						if td.State.Error != nil {
							line += " (error: " + *td.State.Error + ")"
						} else if td.State.Output != nil {
							line += " ✓"
						}
					} else {
						line += " (interrupted)"
					}
					toolCalls = append(toolCalls, line)
				}
			case session.PartText:
				if m.Info.Role == session.RoleAssistant {
					var td session.TextPartData
					if json.Unmarshal(p.Data, &td) == nil && strings.TrimSpace(td.Text) != "" {
						partialText = append(partialText, td.Text)
					}
				}
			}
		}
	}

	if len(toolCalls) > 0 {
		b.WriteString("\n## 已进行到的步骤（工具调用）\n")
		for _, tc := range toolCalls {
			b.WriteString("- " + tc + "\n")
		}
	}
	if len(partialText) > 0 {
		b.WriteString("\n## 中断前最后一次部分输出\n")
		b.WriteString(truncateForContext(strings.Join(partialText, "\n"), 1500))
		b.WriteString("\n")
	}
	b.WriteString("\n请根据以上上下文，继续完成这个被中断的任务。\n")

	summary := b.String()
	if !strings.Contains(summary, "## 原始任务") && len(toolCalls) == 0 && len(partialText) == 0 {
		return ""
	}
	return summary
}

// persistInterruptedContextToMemory writes the interrupted task context into the
// agentic memory graph as a fact node. This allows the model to recall it via
// memory_recall or see it in the L1 session summary — without modifying the
// user's original message content. The fact uses a fixed key so each new
// interruption overwrites the previous one.
func (s *Server) persistInterruptedContextToMemory(ws *WorkspaceHandle, sessionID session.SessionID, ctxSummary string) {
	if s.loopRunner == nil || s.loopRunner.Memory == nil || !s.loopRunner.Memory.Enabled() {
		return
	}
	mem := s.loopRunner.Memory
	if mem.Store == nil {
		return
	}
	if err := mem.Store.EnsureSession(string(sessionID)); err != nil {
		slog.Warn("persist interrupted context: ensure session failed", "err", err)
		return
	}
	const factKey = "interrupted-task-context"
	if _, err := mem.Store.AddNode(memory.Node{
		SessionID: string(sessionID),
		Type:      memory.TypeFact,
		Key:       factKey,
		Question:  "上次未完成的任务上下文",
		Response:  ctxSummary,
		Content:   "上次未完成的任务上下文 [ANSWER] " + ctxSummary,
		Labels:    []string{"interrupted-task", "task-context", "recovery"},
	}); err != nil {
		slog.Warn("persist interrupted context: add node failed", "err", err)
		return
	}
	slog.Debug("persisted interrupted task context to memory", "session", sessionID, "len", len(ctxSummary))
}

// truncateForContext limits a string to maxChars, appending an ellipsis when cut.
func truncateForContext(s string, maxChars int) string {
	s = strings.TrimSpace(s)
	if len(s) <= maxChars {
		return s
	}
	return s[:maxChars] + "\n... (已截断)"
}

// drainPromptQueueAfterLoop starts the next queued agent prompt after a successful loop exit.
func (s *Server) drainPromptQueueAfterLoop(ws *WorkspaceHandle, sessionID session.SessionID) {
	item, err := ws.Store.PeekPromptFIFO(sessionID)
	if err != nil {
		slog.Error("peek prompt queue", "session", sessionID, "err", err)
		return
	}
	if item == nil {
		return
	}
	agent := item.Agent
	if agent == "" {
		agent = "build"
	}
	// Remove from queue first so a successful startSessionLoop cannot double-drain the same item.
	if err := ws.Store.DeletePromptQueueItem(sessionID, item.ID); err != nil {
		slog.Error("delete drained prompt", "session", sessionID, "err", err)
		return
	}
	s.publishPromptQueueUpdated(sessionID)
	if err := s.submitUserPrompt(ws, sessionID, item.Content, agent, item.Model, item.ViewportWidth, item.ViewportHeight, item.ReasoningMode, item.Files); err != nil {
		slog.Error("drain prompt queue submit failed", "session", sessionID, "err", err)
		item.ID = "" // new id on re-insert
		if reErr := ws.Store.EnqueuePrompt(item); reErr != nil {
			slog.Error("re-enqueue failed prompt", "session", sessionID, "err", reErr)
		} else {
			s.publishPromptQueueUpdated(sessionID)
		}
	}
}
