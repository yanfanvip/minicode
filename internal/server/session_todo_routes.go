package server

import (
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"

	"github.com/prasenjeet-symon/minicode/internal/session"
)

// sessionTodoItem is one open finding of the session's checklist, as rendered by
// the TODO panel.
type sessionTodoItem struct {
	ID           string `json:"id"`
	Kind         string `json:"kind"`
	Content      string `json:"content"`
	Status       string `json:"status"`
	UpdatedAt    int64  `json:"updatedAt"`
	SessionID    string `json:"sessionId"`
	SessionTitle string `json:"sessionTitle,omitempty"`
}

// sessionTodoSnapshot is what the TODO panel shows for one session: the current
// progress/plan written by task_summary(progress) plus the open checklist of the
// whole project directory (the same scope the agent sees in its L1 context).
type sessionTodoSnapshot struct {
	SessionID string            `json:"sessionId"`
	Progress  string            `json:"progress,omitempty"`
	Items     []sessionTodoItem `json:"items"`
}

// openItemsLimit bounds the checklist sent to the panel — the same cap the agent
// sees in L1, so the panel never claims more than the model is working from.
const openItemsLimit = 20

// handleGetSessionTodo returns the session's TODO snapshot for the disclosure
// panel: the running progress of this session and the open items of the project
// directory. Read-only; never creates a workspace for an unknown session.
func (s *Server) handleGetSessionTodo(w http.ResponseWriter, r *http.Request) {
	sessionID := chi.URLParam(r, "sessionID")
	ws, ok := s.requestWorkspaceForSession(w, r, session.SessionID(sessionID))
	if !ok {
		return
	}

	sess, err := ws.Store.Get(session.SessionID(sessionID))
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if sess == nil {
		http.Error(w, "session not found", http.StatusNotFound)
		return
	}

	snapshot, err := buildSessionTodoSnapshot(ws.Store, sess, openItemsLimit)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, snapshot)
}

// buildSessionTodoSnapshot assembles the panel payload: this session's running
// progress plus the open items of its project directory — the same scope the
// agent sees in its L1 context, so the panel and the model never disagree about
// what is still open.
func buildSessionTodoSnapshot(store *session.Store, sess *session.Session, limit int) (*sessionTodoSnapshot, error) {
	scope := strings.TrimSpace(sess.ProjectID)
	if scope == "" {
		scope = strings.TrimSpace(sess.Directory)
	}

	snapshot := &sessionTodoSnapshot{
		SessionID: string(sess.ID),
		Items:     []sessionTodoItem{},
	}
	if progress, ok := session.ProgressSummaryText(sess.TaskSummary); ok {
		snapshot.Progress = progress
	}

	items, err := store.ListOpenItemsFor(scope, sess.ID, limit)
	if err != nil {
		return nil, err
	}
	for _, it := range items {
		snapshot.Items = append(snapshot.Items, sessionTodoItem{
			ID:           it.ID,
			Kind:         it.Kind,
			Content:      it.Content,
			Status:       it.Status,
			UpdatedAt:    it.UpdatedAt,
			SessionID:    string(it.SessionID),
			SessionTitle: it.SessionTitle,
		})
	}
	return snapshot, nil
}
