package server

import (
	"path/filepath"
	"testing"

	"github.com/prasenjeet-symon/minicode/internal/db"
	"github.com/prasenjeet-symon/minicode/internal/session"
)

func TestWebSearchClaimPerUserMessage(t *testing.T) {
	database, err := db.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { database.Close() })

	pool := NewWorkspacePool(nil)
	dir := t.TempDir()
	ws := &WorkspaceHandle{Dir: dir, Store: session.NewStore(database)}
	pool.handles = map[string]*WorkspaceHandle{dir: ws}
	s := &Server{dir: dir, pool: pool}

	sid := session.NewSessionID()
	user1 := session.NewMessageID()
	user2 := session.NewMessageID()

	if !s.claimWebSearch(sid, user1) {
		t.Fatal("expected first claim to succeed")
	}
	if s.claimWebSearch(sid, user1) {
		t.Fatal("expected second claim for same user message to fail")
	}
	if !s.claimWebSearch(sid, user2) {
		t.Fatal("expected claim for new user message to succeed")
	}

	s.releaseWebSearch(sid, user2)
	if !s.claimWebSearch(sid, user2) {
		t.Fatal("expected claim after release to succeed")
	}
}

func TestWebSearchLatestUserMessageID(t *testing.T) {
	database, err := db.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { database.Close() })

	store := session.NewStore(database)
	dir := t.TempDir()
	pool := NewWorkspacePool(nil)
	ws := &WorkspaceHandle{Dir: dir, Store: store}
	pool.handles = map[string]*WorkspaceHandle{dir: ws}
	s := &Server{dir: dir, pool: pool}

	sid := session.NewSessionID()
	if err := store.Create(&session.Session{
		ID: sid, ProjectID: dir, Directory: dir, Title: "t",
		CreatedAt: session.Now(), UpdatedAt: session.Now(),
	}); err != nil {
		t.Fatal(err)
	}

	user1 := &session.MessageInfo{ID: session.NewMessageID(), SessionID: sid, Role: session.RoleUser, CreatedAt: 100}
	user2 := &session.MessageInfo{ID: session.NewMessageID(), SessionID: sid, Role: session.RoleUser, CreatedAt: 200}
	asst := &session.MessageInfo{ID: session.NewMessageID(), SessionID: sid, Role: session.RoleAssistant, CreatedAt: 150}

	for _, msg := range []*session.MessageInfo{user1, asst, user2} {
		if err := store.CreateMessage(msg); err != nil {
			t.Fatal(err)
		}
	}

	got := s.latestUserMessageID(sid)
	if got != user2.ID {
		t.Fatalf("latest user message = %q, want %q", got, user2.ID)
	}
}
