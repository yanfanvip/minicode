package server

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/prasenjeet-symon/minicode/internal/note"
	"github.com/prasenjeet-symon/minicode/internal/provider"
	"github.com/prasenjeet-symon/minicode/internal/session"
)

func (s *Server) handleListSessions(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.requestWorkspace(w, r)
	if !ok {
		return
	}
	directory := ws.Dir

	sessions, err := ws.Store.List(directory)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if sessions == nil {
		sessions = []*session.Session{}
	}
	writeJSON(w, http.StatusOK, sessions)
}

func (s *Server) handleCreateSession(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.requestWorkspace(w, r)
	if !ok {
		return
	}
	var input struct {
		Directory   string `json:"directory"`
		Model       string `json:"model,omitempty"`
		SessionType string `json:"sessionType,omitempty"`
	}
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		http.Error(w, "invalid request body", http.StatusBadRequest)
		return
	}
	dir := input.Directory
	if dir == "" {
		dir = s.resolveDir(r)
	} else {
		dir = NormalizePath(dir)
	}

	sessionType := strings.TrimSpace(input.SessionType)
	if sessionType == "" {
		sessionType = "build"
	}

	sess := &session.Session{
		ID:          session.NewSessionID(),
		ProjectID:   dir,
		Directory:   dir,
		Title:       "新会话",
		Model:       input.Model,
		SessionType: sessionType,
		CreatedAt:   session.Now(),
		UpdatedAt:   session.Now(),
	}

	if err := ws.Store.Create(sess); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	s.bus.Publish("session.created", sess)
	writeJSON(w, http.StatusCreated, sess)
}

func (s *Server) handleGetSession(w http.ResponseWriter, r *http.Request) {
	id := session.SessionID(chi.URLParam(r, "sessionID"))
	ws, ok := s.requestWorkspaceForSession(w, r, id)
	if !ok {
		return
	}
	sess, err := ws.Store.Get(id)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if sess == nil {
		http.Error(w, "session not found", http.StatusNotFound)
		return
	}
	writeJSON(w, http.StatusOK, sess)
}

func (s *Server) handleUpdateSession(w http.ResponseWriter, r *http.Request) {
	id := session.SessionID(chi.URLParam(r, "sessionID"))
	ws, ok := s.requestWorkspaceForSession(w, r, id)
	if !ok {
		return
	}
	sess, err := ws.Store.Get(id)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if sess == nil {
		http.Error(w, "session not found", http.StatusNotFound)
		return
	}

	var update struct {
		Title       *string `json:"title"`
		Model       *string `json:"model"`
		Permission  *string `json:"permission"`
		SessionType *string `json:"sessionType"`
	}
	if err := json.NewDecoder(r.Body).Decode(&update); err != nil {
		http.Error(w, "invalid request body", http.StatusBadRequest)
		return
	}

	if update.Title != nil {
		sess.Title = *update.Title
	}
	if update.Model != nil {
		sess.Model = *update.Model
	}
	if update.Permission != nil {
		sess.Permission = *update.Permission
	}
	if update.SessionType != nil {
		sess.SessionType = strings.TrimSpace(*update.SessionType)
	}
	sess.UpdatedAt = session.Now()

	if err := ws.Store.Update(sess); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	s.bus.Publish("session.updated", sess)
	writeJSON(w, http.StatusOK, sess)
}

func (s *Server) handleDeleteSession(w http.ResponseWriter, r *http.Request) {
	id := session.SessionID(chi.URLParam(r, "sessionID"))
	ws, ok := s.requestWorkspaceForSession(w, r, id)
	if !ok {
		return
	}

	// Abort any running agent loop for this session before deleting
	s.mu.Lock()
	if cancel, ok := s.running[id]; ok {
		cancel()
		delete(s.running, id)
		delete(s.runningToken, id)
		delete(s.runningDir, id)
	}
	s.mu.Unlock()

	// Finalize any note that was being generated for this session
	if n, noteErr := ws.NoteStore.GetBySessionID(string(id)); noteErr == nil && n != nil && n.Status == note.StatusGenerating {
		// Collect whatever content exists in the assistant messages
		content := ""
		if msgs, msgsErr := ws.Store.GetMessages(id, "", 1000); msgsErr == nil {
			for i := len(msgs) - 1; i >= 0; i-- {
				if msgs[i].Info.Role == session.RoleAssistant {
					for _, p := range msgs[i].Parts {
						if p.Type == session.PartText {
							var data session.TextPartData
							if json.Unmarshal(p.Data, &data) == nil && data.Text != "" {
								content = data.Text
							}
						}
					}
					if content != "" {
						break
					}
				}
			}
		}
		reason := "aborted"
		if finErr := ws.NoteStore.FinalizeBySession(string(id), content, reason); finErr != nil {
			slog.Warn("finalize note on session delete", "session", id, "err", finErr)
		} else {
			s.bus.Publish("note.updated", map[string]string{"sessionId": string(id)})
		}
	}

	if err := ws.Store.Delete(id); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	s.clearWebSearchUsage(id)
	s.bus.Publish("session.deleted", map[string]string{"id": string(id)})
	w.WriteHeader(http.StatusNoContent)
}

// handleRunningSessions returns the set of session IDs with active agent loops
// in the current workspace.  The frontend uses this to bootstrap / resync the
// running-session indicator after page load or SSE reconnection.
func (s *Server) handleRunningSessions(w http.ResponseWriter, r *http.Request) {
	ws, ok := s.requestWorkspace(w, r)
	if !ok {
		return
	}
	s.mu.Lock()
	ids := make([]string, 0)
	for id, dir := range s.runningDir {
		if dir == ws.Dir {
			ids = append(ids, string(id))
		}
	}
	s.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{
		"sessionIds": ids,
	})
}

// handleSessionStatus reports whether an agent loop is currently running for the session.
// Frontend uses this as the authoritative busy signal (not message finish heuristics).
func (s *Server) handleSessionStatus(w http.ResponseWriter, r *http.Request) {
	sessionID := session.SessionID(chi.URLParam(r, "sessionID"))
	if _, ok := s.requestWorkspaceForSession(w, r, sessionID); !ok {
		return
	}
	s.mu.Lock()
	_, running := s.running[sessionID]
	s.mu.Unlock()
	writeJSON(w, http.StatusOK, map[string]any{
		"sessionId": string(sessionID),
		"running":   running,
	})
}

func (s *Server) handleAbortSession(w http.ResponseWriter, r *http.Request) {
	sessionID := session.SessionID(chi.URLParam(r, "sessionID"))
	ws, ok := s.requestWorkspaceForSession(w, r, sessionID)
	if !ok {
		return
	}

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
		slog.Info("aborted session", "session", sessionID)
	}
	if s.askUser != nil {
		s.askUser.CancelSession(string(sessionID))
	}

	// Mark the last unfinished assistant message as aborted and cancel all in-progress tool calls
	messages, err := ws.Store.GetMessages(sessionID, "", 100)
	if err == nil {
		abortedReason := "aborted"

		for i := len(messages) - 1; i >= 0; i-- {
			m := messages[i]

			// Mark first unfinished assistant message as aborted
			if m.Info.Role == session.RoleAssistant && m.Info.Finish == nil && m.Info.Error == nil {
				m.Info.Finish = &abortedReason
				if err := ws.Store.UpdateMessage(&m.Info); err != nil {
					slog.Error("update aborted message", "err", err)
				}
				slog.Info("marked message as aborted", "session", sessionID, "message", m.Info.ID)
				s.bus.Publish("message.updated", &m.Info)
			}

			// Cancel all in-progress tool calls in all messages
			if len(m.Parts) > 0 {
				for i := range m.Parts {
					part := &m.Parts[i]
					if part.Type == session.PartTool {
						var toolData session.ToolPartData
						if err := json.Unmarshal(part.Data, &toolData); err == nil {
							// Check if tool is still running or pending
							if toolData.State.Status == session.ToolPending || toolData.State.Status == session.ToolRunning {
								cancelledErr := "Request cancelled by user"
								toolData.State.Status = session.ToolError
								toolData.State.Error = &cancelledErr
								toolData.State.Time.End = session.Now()

								updatedData, _ := json.Marshal(toolData)
								part.Data = updatedData
								part.UpdatedAt = session.Now()

								if err := ws.Store.UpdatePart(part); err != nil {
									slog.Error("update cancelled tool part", "err", err)
								}
								slog.Info("cancelled tool call", "session", sessionID, "tool", toolData.Tool, "callId", toolData.CallID)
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
	}

	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleGetMessages(w http.ResponseWriter, r *http.Request) {
	sessionID := session.SessionID(chi.URLParam(r, "sessionID"))
	ws, ok := s.requestWorkspaceForSession(w, r, sessionID)
	if !ok {
		return
	}
	before := session.MessageID(r.URL.Query().Get("before"))
	after := session.MessageID(r.URL.Query().Get("after"))
	around := session.MessageID(r.URL.Query().Get("around"))
	cursorCount := 0
	if before != "" {
		cursorCount++
	}
	if after != "" {
		cursorCount++
	}
	if around != "" {
		cursorCount++
	}
	if cursorCount > 1 {
		http.Error(w, "before, after, and around are mutually exclusive", http.StatusBadRequest)
		return
	}

	var page *session.MessagePage
	var err error
	if around != "" {
		page, err = ws.Store.GetMessagesAround(sessionID, around, 50)
	} else {
		page, err = ws.Store.GetMessagePage(sessionID, before, after, 50)
	}
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if page == nil {
		http.Error(w, "message not found", http.StatusNotFound)
		return
	}
	if page.Items == nil {
		page.Items = []*session.MessageWithParts{}
	}
	writeJSON(w, http.StatusOK, page)
}

func (s *Server) handleGetMessage(w http.ResponseWriter, r *http.Request) {
	sessionID := session.SessionID(chi.URLParam(r, "sessionID"))
	messageID := session.MessageID(chi.URLParam(r, "messageID"))
	ws, ok := s.requestWorkspaceForSession(w, r, sessionID)
	if !ok {
		return
	}

	msg, err := ws.Store.GetMessage(messageID)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if msg == nil {
		http.Error(w, "message not found", http.StatusNotFound)
		return
	}
	writeJSON(w, http.StatusOK, msg)
}

func (s *Server) handleGetUserPrompts(w http.ResponseWriter, r *http.Request) {
	sessionID := session.SessionID(chi.URLParam(r, "sessionID"))
	ws, ok := s.requestWorkspaceForSession(w, r, sessionID)
	if !ok {
		return
	}

	prompts, err := ws.Store.GetUserPrompts(sessionID)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if prompts == nil {
		prompts = []*session.UserPrompt{}
	}
	writeJSON(w, http.StatusOK, prompts)
}

func (s *Server) handlePrompt(w http.ResponseWriter, r *http.Request) {
	sessionID := session.SessionID(chi.URLParam(r, "sessionID"))
	ws, ok := s.requestWorkspaceForSession(w, r, sessionID)
	if !ok {
		return
	}

	var input struct {
		Content        string `json:"content"`
		Agent          string `json:"agent,omitempty"`
		Model          string `json:"model,omitempty"`
		ViewportWidth  int    `json:"viewportWidth,omitempty"`
		ViewportHeight int    `json:"viewportHeight,omitempty"`
		ReasoningMode  string `json:"reasoningMode,omitempty"`
	}
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		http.Error(w, "invalid request body", http.StatusBadRequest)
		return
	}

	sess, err := ws.Store.Get(sessionID)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	agentName := strings.TrimSpace(input.Agent)
	if agentName == "" {
		agentName = "build"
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
	} else if strings.TrimSpace(input.Agent) == "" {
		if t := strings.TrimSpace(sess.SessionType); t != "" {
			agentName = t
		}
	}

	// Update session model if provided and different
	if input.Model != "" && sess.Model != input.Model {
		sess.Model = input.Model
		sess.UpdatedAt = session.Now()
		if err := ws.Store.Update(sess); err != nil {
			slog.Error("update session model", "err", err)
		}
	}

	if agentName != sess.SessionType {
		sess.SessionType = agentName
		sess.UpdatedAt = session.Now()
		if err := ws.Store.Update(sess); err != nil {
			slog.Error("update session type", "err", err)
		}
	}

	if err := s.submitUserPrompt(ws, sessionID, input.Content, agentName, input.Model, input.ViewportWidth, input.ViewportHeight, input.ReasoningMode); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) handleRetryPrompt(w http.ResponseWriter, r *http.Request) {
	sessionID := session.SessionID(chi.URLParam(r, "sessionID"))
	ws, ok := s.requestWorkspaceForSession(w, r, sessionID)
	if !ok {
		return
	}

	var input struct {
		MessageID      string `json:"messageId"`
		Agent          string `json:"agent,omitempty"`
		Model          string `json:"model,omitempty"`
		ViewportWidth  int    `json:"viewportWidth,omitempty"`
		ViewportHeight int    `json:"viewportHeight,omitempty"`
		ReasoningMode  string `json:"reasoningMode,omitempty"`
	}
	if err := json.NewDecoder(r.Body).Decode(&input); err != nil {
		http.Error(w, "invalid request body", http.StatusBadRequest)
		return
	}
	messageID := session.MessageID(strings.TrimSpace(input.MessageID))
	if messageID == "" {
		http.Error(w, "messageId is required", http.StatusBadRequest)
		return
	}

	msg, err := ws.Store.GetMessage(messageID)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if msg == nil || msg.Info.SessionID != sessionID {
		http.Error(w, "message not found", http.StatusNotFound)
		return
	}
	if msg.Info.Role != session.RoleUser {
		http.Error(w, "only user messages can be retried", http.StatusBadRequest)
		return
	}

	if err := ws.Store.DeleteMessagesAfter(sessionID, messageID); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	sess, err := ws.Store.Get(sessionID)
	if err != nil || sess == nil {
		http.Error(w, "session not found", http.StatusNotFound)
		return
	}

	agentName := strings.TrimSpace(input.Agent)
	if agentName == "" {
		agentName = strings.TrimSpace(sess.SessionType)
	}
	if agentName == "" {
		agentName = "build"
	}

	if input.Model != "" && sess.Model != input.Model {
		sess.Model = input.Model
		sess.UpdatedAt = session.Now()
		if err := ws.Store.Update(sess); err != nil {
			slog.Error("update session model on retry", "err", err)
		}
	}

	s.startSessionLoop(ws, sessionID, agentName, input.ViewportWidth, input.ViewportHeight, input.ReasoningMode, nil)

	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) startSessionLoop(ws *WorkspaceHandle, sessionID session.SessionID, agentName string, viewportWidth, viewportHeight int, reasoningMode string, onSuccess func()) {
	// Mark any unfinished assistant messages as aborted.
	if orphans, err := ws.Store.GetMessages(sessionID, "", 100); err == nil {
		abortedReason := "aborted"
		for _, m := range orphans {
			if m.Info.Role == session.RoleAssistant && m.Info.Finish == nil && m.Info.Error == nil {
				m.Info.Finish = &abortedReason
				if updateErr := ws.Store.UpdateMessage(&m.Info); updateErr == nil {
					s.bus.Publish("message.updated", &m.Info)
				}
			}
		}
	}

	ctx, cancel := context.WithCancel(context.Background())
	s.mu.Lock()
	if old, ok := s.running[sessionID]; ok {
		old()
		slog.Debug("cancelled previous running loop", "session", sessionID)
	}
	s.nextToken++
	token := s.nextToken
	s.running[sessionID] = cancel
	s.runningToken[sessionID] = token
	s.runningDir[sessionID] = ws.Dir
	s.mu.Unlock()

	s.bus.Publish("loop.started", map[string]string{
		"sessionId": string(sessionID),
		"directory": ws.Dir,
	})

	go func() {
		loopErr := s.loopRunner.RunLoop(s.loopRunner.WithWorkspace(ctx, ws.Dir), sessionID, agentName, viewportWidth, viewportHeight, reasoningMode)
		if loopErr != nil {
			slog.Error("agent loop error", "session", sessionID, "err", loopErr)
		} else if onSuccess != nil {
			onSuccess()
		}

		// Clear running state, then optionally drain the prompt queue.
		// Abort deletes the token before cancel — so aborted loops do not drain.
		// A replaced loop also fails the token check.
		s.mu.Lock()
		stillCurrent := s.runningToken[sessionID] == token
		if stillCurrent {
			delete(s.running, sessionID)
			delete(s.runningToken, sessionID)
			delete(s.runningDir, sessionID)
		}
		s.mu.Unlock()

		// After a successful loop, regenerate the session title via LLM so it
		// reflects the full conversation rather than just the first message.
		if stillCurrent && loopErr == nil {
			go s.regenerateTitleAfterLoop(ws.Dir, sessionID, agentName)
		}

		if stillCurrent && loopErr == nil && agentName == "build" {
			s.drainPromptQueueAfterLoop(ws, sessionID)
		}
	}()
}

// generateTitle uses the LLM to generate a short title from the first message
// content and updates the session. Runs in a goroutine — failures are logged
// but never block the user's prompt.
// When force is true, it overwrites any existing title (used for post-loop
// regeneration). When force is false, it only sets the title if it is still
// the default "新会话" (used for first-prompt generation).
func (s *Server) generateTitle(dir string, sessionID session.SessionID, firstMessage string, model string, force bool) {
	store := s.storeForDir(dir)
	if store == nil {
		slog.Warn("generateTitle: workspace store unavailable", "dir", dir)
		return
	}
	// Truncate very long messages to avoid wasting tokens
	content := firstMessage
	if len(content) > 500 {
		content = content[:500]
	}

	// Attempt LLM-based title generation; fall back to local truncation only
	// on first prompt (force=false). When force=true (post-loop regeneration),
	// a failed LLM call means we keep the existing title rather than degrading
	// to a raw content truncation.
	generated := s.generateTitleViaLLM(model, content)
	if generated == "" {
		if force {
			slog.Debug("generateTitle: LLM failed in forced mode, keeping existing title", "session", sessionID)
			return
		}
		generated = fallbackTitleFromContent(firstMessage)
		slog.Debug("generateTitle: using fallback title", "session", sessionID, "title", generated)
	}

	// Re-fetch the session to avoid stale data (title may have been manually changed)
	sess, err := store.Get(sessionID)
	if err != nil || sess == nil {
		slog.Warn("generateTitle: session not found", "err", err)
		return
	}
	// When not forced, only update if the title is still the default — don't
	// overwrite a user-set title or a previously generated title.
	if !force && sess.Title != "新会话" {
		slog.Debug("generateTitle: title was manually changed, skipping", "session", sessionID)
		return
	}

	sess.Title = generated
	sess.UpdatedAt = session.Now()
	if err := store.Update(sess); err != nil {
		slog.Error("generateTitle: failed to update session title", "err", err)
		return
	}

	s.bus.Publish("session.updated", sess)
	slog.Debug("generateTitle: updated session title", "session", sessionID, "title", generated)
}

// regenerateTitleAfterLoop is called after a successful agent loop to
// regenerate the session title using the full conversation context. It
// collects the first user message and sends it to generateTitle with
// force=true so the title always reflects the latest execution.
func (s *Server) regenerateTitleAfterLoop(dir string, sessionID session.SessionID, agentName string) {
	store := s.storeForDir(dir)
	if store == nil {
		return
	}
	msgs, err := store.GetMessages(sessionID, "", 100)
	if err != nil || len(msgs) == 0 {
		return
	}
	// Find the first user message to base the title on.
	var firstUserText string
	for _, m := range msgs {
		if m.Info.Role != session.RoleUser {
			continue
		}
		for _, p := range m.Parts {
			if p.Type == session.PartText {
				var td session.TextPartData
				if json.Unmarshal(p.Data, &td) == nil && strings.TrimSpace(td.Text) != "" {
					firstUserText = td.Text
					break
				}
			}
		}
		if firstUserText != "" {
			break
		}
	}
	if firstUserText == "" {
		return
	}
	// Resolve model from session for LLM title generation.
	sess, err := store.Get(sessionID)
	if err != nil || sess == nil {
		return
	}
	s.generateTitle(dir, sessionID, firstUserText, sess.Model, true)
}

// generateTitleViaLLM attempts to generate a title using the LLM provider.
// Returns empty string on any failure (provider unavailable, stream error, etc.).
func (s *Server) generateTitleViaLLM(model string, content string) string {
	var p provider.Provider
	if model != "" {
		p = s.registry.ResolveProvider(model)
	}
	if p == nil {
		p = s.defaultProvider
	}
	if p == nil {
		slog.Warn("generateTitle: no provider available, using fallback")
		return ""
	}

	// Use a fast model for title generation to minimize latency and cost.
	// Falls back to the session model if no fast alternative is available.
	titleModel := model
	for _, m := range p.Models() {
		// Prefer haiku-class models for title generation
		if strings.Contains(strings.ToLower(m.ID), "haiku") ||
			strings.Contains(strings.ToLower(m.ID), "mini") ||
			strings.Contains(strings.ToLower(m.ID), "flash") {
			titleModel = m.ID
			break
		}
	}

	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	promptContent, _ := json.Marshal(
		"请为以下消息开始的对话生成一个非常简短的标题（最多 5-8 个词）。" +
			"仅输出标题，不要引号、不要末尾标点、不要解释。" +
			"标题应捕捉主要主题或意图。\n\n消息：" + content,
	)

	req := provider.StreamRequest{
		Model:    titleModel,
		System:   []string{"你生成简体中文的简洁描述性标题。仅输出标题文本，不要其他内容。"},
		Messages: []provider.ModelMessage{{Role: "user", Content: promptContent}},
		Abort:    ctx,
	}

	ch, err := p.StreamChat(ctx, req)
	if err != nil {
		slog.Warn("generateTitle: stream failed, will use fallback", "err", err)
		return ""
	}

	var title strings.Builder
	for evt := range ch {
		if evt.Type == provider.EventTextDelta {
			title.WriteString(evt.Text)
		}
		if evt.Type == provider.EventError {
			slog.Warn("generateTitle: stream error, will use fallback", "err", evt.Error)
			return ""
		}
	}

	generated := strings.TrimSpace(title.String())
	// Strip surrounding quotes if the model adds them
	generated = strings.Trim(generated, "\"'`")
	if generated == "" {
		slog.Warn("generateTitle: empty title from LLM, will use fallback")
		return ""
	}
	// Cap title length
	if len(generated) > 100 {
		generated = generated[:100] + "…"
	}
	return generated
}

// fallbackTitlePreview creates an immediate short preview title from user input,
// used as the initial title before LLM generation completes.
func fallbackTitlePreview(content string) string {
	content = strings.TrimSpace(content)
	if content == "" {
		return "新会话"
	}
	// Use first line only
	if idx := strings.IndexByte(content, '\n'); idx > 0 {
		content = content[:idx]
	}
	content = strings.TrimLeft(content, "# ")
	const maxLen = 10
	runes := []rune(content)
	if len(runes) > maxLen {
		return string(runes[:maxLen]) + "..."
	}
	return content
}

// fallbackTitleFromContent creates a simple title by truncating the first message.
// Used when LLM-based title generation is unavailable.
func fallbackTitleFromContent(content string) string {
	// Take first line, strip leading/trailing whitespace
	content = strings.TrimSpace(content)
	if content == "" {
		return "新会话"
	}
	// Use first line only
	if idx := strings.IndexByte(content, '\n'); idx > 0 {
		content = content[:idx]
	}
	// Remove markdown headings prefix
	content = strings.TrimLeft(content, "# ")
	// Trim to reasonable title length
	const maxLen = 30
	runes := []rune(content)
	if len(runes) > maxLen {
		return string(runes[:maxLen]) + "…"
	}
	return content
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	data, err := json.Marshal(v)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}

	// Base64-encode the JSON body to avoid antivirus false-positive malware
	// detection when the response contains code snippets. The frontend
	// automatically detects and decodes this via the X-Content-Encoded header.
	encoded := base64Encode(data)

	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("X-Content-Encoded", "base64")
	w.WriteHeader(status)
	w.Write(encoded)
}

// base64Encode returns the standard base64 encoding of data with no line breaks,
// suitable for embedding directly in an HTTP response body.
func base64Encode(data []byte) []byte {
	dst := make([]byte, base64.StdEncoding.EncodedLen(len(data)))
	base64.StdEncoding.Encode(dst, data)
	return dst
}
