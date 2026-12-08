package server

import (
	"path/filepath"
	"testing"

	"github.com/prasenjeet-symon/minicode/internal/db"
	"github.com/prasenjeet-symon/minicode/internal/session"
)

// The TODO panel must show exactly what the agent sees in its L1 checklist: the
// current session's progress plus the open items of the whole project directory.
// A panel scoped only to the current session would contradict the model's own
// context, and a missing progress filter would show a finished summary as a
// running plan.
func TestBuildSessionTodoSnapshot(t *testing.T) {
	dir := t.TempDir()
	database, err := db.Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { database.Close() })
	store := session.NewStore(database)

	if err := store.Create(&session.Session{ID: "ses_a", ProjectID: "/proj", Directory: "/proj/sub", Title: "当前", SessionType: "build"}); err != nil {
		t.Fatal(err)
	}
	if err := store.Create(&session.Session{ID: "ses_b", Directory: "/proj", Title: "另一个会话", SessionType: "build"}); err != nil {
		t.Fatal(err)
	}
	if err := store.Create(&session.Session{ID: "ses_other", Directory: "/other", Title: "别的项目", SessionType: "build"}); err != nil {
		t.Fatal(err)
	}

	if err := store.UpdateTaskSummary("ses_a", session.ProgressSummaryPrefix+"[重构] 完成 A，下一步 B"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.AddSessionItem("ses_a", session.ItemKindTodo, "写测试"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.AddSessionItem("ses_b", session.ItemKindIssue, "跨会话遗留问题"); err != nil {
		t.Fatal(err)
	}
	if _, err := store.AddSessionItem("ses_other", session.ItemKindTodo, "别的目录"); err != nil {
		t.Fatal(err)
	}
	done, err := store.AddSessionItem("ses_a", session.ItemKindTodo, "已完成项")
	if err != nil {
		t.Fatal(err)
	}
	if err := store.SetSessionItemStatus(done.ID, session.ItemStatusDone); err != nil {
		t.Fatal(err)
	}

	sess, err := store.Get("ses_a")
	if err != nil || sess == nil {
		t.Fatalf("load session: %v", err)
	}
	snap, err := buildSessionTodoSnapshot(store, sess, openItemsLimit)
	if err != nil {
		t.Fatal(err)
	}

	if snap.SessionID != "ses_a" {
		t.Fatalf("unexpected session id %q", snap.SessionID)
	}
	if snap.Progress != "[重构] 完成 A，下一步 B" {
		t.Fatalf("unexpected progress %q", snap.Progress)
	}
	if len(snap.Items) != 2 {
		t.Fatalf("expected 2 open items of the project directory, got %d: %+v", len(snap.Items), snap.Items)
	}
	for _, it := range snap.Items {
		if it.SessionID == "ses_other" {
			t.Fatalf("item from another directory leaked in: %+v", it)
		}
		if it.Status != session.ItemStatusOpen {
			t.Fatalf("closed item leaked in: %+v", it)
		}
	}
}

func TestBuildSessionTodoSnapshotIgnoresFinalSummary(t *testing.T) {
	dir := t.TempDir()
	database, err := db.Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { database.Close() })
	store := session.NewStore(database)

	if err := store.Create(&session.Session{ID: "ses_a", Directory: dir, Title: "x", SessionType: "build"}); err != nil {
		t.Fatal(err)
	}
	if err := store.UpdateTaskSummary("ses_a", "已完成所有改动，go build 通过。"); err != nil {
		t.Fatal(err)
	}

	sess, err := store.Get("ses_a")
	if err != nil || sess == nil {
		t.Fatalf("load session: %v", err)
	}
	snap, err := buildSessionTodoSnapshot(store, sess, openItemsLimit)
	if err != nil {
		t.Fatal(err)
	}
	if snap.Progress != "" {
		t.Fatalf("a final summary must not be shown as running progress, got %q", snap.Progress)
	}
	if len(snap.Items) != 0 {
		t.Fatalf("expected no items, got %+v", snap.Items)
	}
}
