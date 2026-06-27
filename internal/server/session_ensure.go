package server

import (
	"fmt"
	"log/slog"
	"strings"

	"github.com/prasenjeet-symon/minicode/internal/plan"
	"github.com/prasenjeet-symon/minicode/internal/session"
)

type ensureSessionOpts struct {
	ID          session.SessionID
	Directory   string
	Model       string
	SessionType string
	Title       string
}

// ensureSession returns an existing session or creates one when the record is missing
// (e.g. stale frontend URL after DB reset). Uses opts.ID when set; otherwise allocates a new id.
func (s *Server) ensureSession(ws *WorkspaceHandle, opts ensureSessionOpts) (*session.Session, error) {
	if ws == nil {
		return nil, fmt.Errorf("workspace unavailable")
	}
	dir := strings.TrimSpace(opts.Directory)
	if dir == "" {
		return nil, fmt.Errorf("session directory required")
	}

	sessionID := opts.ID
	if sessionID == "" {
		sessionID = session.NewSessionID()
	}

	existing, err := ws.Store.Get(sessionID)
	if err != nil {
		return nil, err
	}
	if existing != nil {
		return existing, nil
	}

	sessionType := strings.TrimSpace(opts.SessionType)
	if sessionType == "" {
		sessionType = "build"
	}
	title := strings.TrimSpace(opts.Title)
	if title == "" {
		title = "New session"
	}

	sess := &session.Session{
		ID:          sessionID,
		ProjectID:   dir,
		Directory:   dir,
		Title:       title,
		Model:       opts.Model,
		SessionType: sessionType,
		CreatedAt:   session.Now(),
		UpdatedAt:   session.Now(),
	}
	if err := ws.Store.Create(sess); err != nil {
		return nil, fmt.Errorf("create session: %w", err)
	}
	s.bus.Publish("session.created", sess)
	slog.Info("recreated missing session", "session", sessionID, "dir", dir, "type", sessionType)
	return sess, nil
}

// ensurePlanSession makes sure the plan's linked session exists, recreating it when missing.
func (s *Server) ensurePlanSession(ws *WorkspaceHandle, p *plan.Plan, model string) (session.SessionID, error) {
	if p == nil {
		return "", fmt.Errorf("plan is nil")
	}
	sessionID := session.SessionID(p.SessionID)
	if sessionID == "" {
		sessionID = session.NewSessionID()
	}

	title := "新计划"
	if t := strings.TrimSpace(p.Title); t != "" {
		title = "Plan: " + t
	}
	planModel := model
	if planModel == "" {
		planModel = p.Model
	}

	sess, err := s.ensureSession(ws, ensureSessionOpts{
		ID:          sessionID,
		Directory:   p.Directory,
		Model:       planModel,
		SessionType: "plan",
		Title:       title,
	})
	if err != nil {
		return "", err
	}

	if p.SessionID != string(sess.ID) {
		p.SessionID = string(sess.ID)
		p.UpdatedAt = plan.Now()
		if err := ws.PlanStore.Update(p); err != nil {
			return sess.ID, fmt.Errorf("update plan session link: %w", err)
		}
		s.bus.Publish("plan.updated", p)
	}
	return sess.ID, nil
}
