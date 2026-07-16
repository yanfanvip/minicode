package server

import (
	"database/sql"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"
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
	content := strings.TrimSpace(input.Content)
	if content == "" {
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
		if err := s.submitUserPrompt(ws, sessionID, content, agentName, input.Model, input.ViewportWidth, input.ViewportHeight, input.ReasoningMode); err != nil {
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

func (s *Server) publishPromptQueueUpdated(sessionID session.SessionID) {
	s.bus.Publish("prompt_queue.updated", map[string]string{
		"sessionId": string(sessionID),
	})
}

// submitUserPrompt creates the user message and starts a session loop (shared by /prompt and drain).
func (s *Server) submitUserPrompt(ws *WorkspaceHandle, sessionID session.SessionID, content, agentName, model string, viewportWidth, viewportHeight int, reasoningMode string) error {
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
		go s.generateTitle(ws.Dir, sessionID, content, model)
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
	textData, _ := json.Marshal(session.TextPartData{Text: content})
	userPart := &session.Part{
		ID:        session.NewPartID(),
		MessageID: userMsg.ID,
		SessionID: sessionID,
		Type:      session.PartText,
		Data:      textData,
		CreatedAt: session.Now(),
		UpdatedAt: session.Now(),
	}
	if err := ws.Store.CreatePart(userPart); err != nil {
		return err
	}
	s.bus.Publish("message.updated", userMsg)
	s.startSessionLoop(ws, sessionID, agentName, viewportWidth, viewportHeight, reasoningMode, nil)
	return nil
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
	if err := s.submitUserPrompt(ws, sessionID, item.Content, agent, item.Model, item.ViewportWidth, item.ViewportHeight, item.ReasoningMode); err != nil {
		slog.Error("drain prompt queue submit failed", "session", sessionID, "err", err)
		item.ID = "" // new id on re-insert
		if reErr := ws.Store.EnqueuePrompt(item); reErr != nil {
			slog.Error("re-enqueue failed prompt", "session", sessionID, "err", reErr)
		} else {
			s.publishPromptQueueUpdated(sessionID)
		}
	}
}
