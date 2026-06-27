package server

import (
	"path/filepath"
	"testing"

	"github.com/prasenjeet-symon/minicode/internal/bus"
	"github.com/prasenjeet-symon/minicode/internal/db"
	"github.com/prasenjeet-symon/minicode/internal/plan"
	"github.com/prasenjeet-symon/minicode/internal/session"
)

func openTestWorkspace(t *testing.T) (*Server, *WorkspaceHandle) {
	t.Helper()
	dir := t.TempDir()
	database, err := db.Open(filepath.Join(dir, "minicode.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close() })
	ws := &WorkspaceHandle{
		Dir:       dir,
		Store:     session.NewStore(database),
		PlanStore: plan.NewStore(database),
	}
	s := &Server{bus: bus.New(8)}
	return s, ws
}

func TestEnsureSession_RecreatesMissingSession(t *testing.T) {
	s, ws := openTestWorkspace(t)
	wantID := session.NewSessionID()

	sess, err := s.ensureSession(ws, ensureSessionOpts{
		ID:          wantID,
		Directory:   ws.Dir,
		Model:       "test/model",
		SessionType: "build",
		Title:       "New session",
	})
	if err != nil {
		t.Fatal(err)
	}
	if sess.ID != wantID {
		t.Fatalf("session id = %q want %q", sess.ID, wantID)
	}

	again, err := s.ensureSession(ws, ensureSessionOpts{ID: wantID, Directory: ws.Dir})
	if err != nil {
		t.Fatal(err)
	}
	if again.ID != wantID {
		t.Fatalf("second call id = %q", again.ID)
	}
}

func TestEnsurePlanSession_RecreatesMissingLinkedSession(t *testing.T) {
	s, ws := openTestWorkspace(t)
	dir := ws.Dir
	now := plan.Now()
	sessID := session.NewSessionID()
	if err := ws.Store.Create(&session.Session{
		ID: sessID, ProjectID: dir, Directory: dir, Title: "Plan: Clock",
		SessionType: "plan", CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		t.Fatal(err)
	}
	p := &plan.Plan{
		ID:        "pln_missing_sess",
		SessionID: string(sessID),
		ProjectID: dir,
		Directory: dir,
		Title:     "Clock",
		Status:    plan.StatusOpen,
		CreatedAt: now,
		UpdatedAt: now,
	}
	if err := ws.PlanStore.Create(p); err != nil {
		t.Fatal(err)
	}
	if _, err := ws.Store.DB().Exec(`DELETE FROM session WHERE id = ?`, sessID); err != nil {
		t.Fatal(err)
	}

	sessionID, err := s.ensurePlanSession(ws, p, "plan/model")
	if err != nil {
		t.Fatal(err)
	}
	if sessionID != sessID {
		t.Fatalf("sessionID = %q want %q", sessionID, sessID)
	}
	sess, err := ws.Store.Get(sessID)
	if err != nil || sess == nil {
		t.Fatalf("expected recreated session, err=%v", err)
	}
	if sess.SessionType != "plan" {
		t.Fatalf("session type = %q", sess.SessionType)
	}
}
