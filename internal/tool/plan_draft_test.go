package tool

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/prasenjeet-symon/minicode/internal/db"
	"github.com/prasenjeet-symon/minicode/internal/plan"
	"github.com/prasenjeet-symon/minicode/internal/session"
)

func testPlanStore(t *testing.T) (*plan.Store, session.SessionID) {
	t.Helper()
	database, err := db.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close() })

	dir := t.TempDir()
	sid := session.NewSessionID()
	now := plan.Now()

	sessStore := session.NewStore(database)
	if err := sessStore.Create(&session.Session{
		ID:          sid,
		ProjectID:   dir,
		Directory:   dir,
		Title:       "Plan chat",
		SessionType: "plan",
		CreatedAt:   now,
		UpdatedAt:   now,
	}); err != nil {
		t.Fatal(err)
	}

	p := &plan.Plan{
		ID:        "pln_test",
		SessionID: string(sid),
		ProjectID: dir,
		Directory: dir,
		Title:     "Test Plan",
		Status:    plan.StatusOpen,
		CreatedAt: now,
		UpdatedAt: now,
	}
	store := plan.NewStore(database)
	if err := store.Create(p); err != nil {
		t.Fatal(err)
	}
	return store, sid
}

func TestReadPlanTool_OffsetLimit(t *testing.T) {
	store, sid := testPlanStore(t)
	draft := "## Goal\n\nBuild feature A.\n\n## Approach\n\nStep one.\n"
	p, _ := store.GetBySessionID(string(sid))
	p.DraftContent = draft
	if err := store.Update(p); err != nil {
		t.Fatal(err)
	}

	tool := NewReadPlanTool(store)
	args := []byte(`{"offset": 2, "limit": 2}`)
	result, err := tool.Execute(context.Background(), args, Context{SessionID: sid})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(result.Output, "Build feature A.") {
		t.Fatalf("expected line 3, got:\n%s", result.Output)
	}
	if !strings.Contains(result.Title, "lines 3") {
		t.Fatalf("unexpected title: %s", result.Title)
	}
}

func TestReadPlanTool_NoDraft(t *testing.T) {
	store, sid := testPlanStore(t)
	result, err := NewReadPlanTool(store).Execute(context.Background(), nil, Context{SessionID: sid})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(result.Output, "No plan draft yet") {
		t.Fatalf("got: %s", result.Output)
	}
}

func TestEditPlanTool_UniqueReplace(t *testing.T) {
	store, sid := testPlanStore(t)
	p, _ := store.GetBySessionID(string(sid))
	p.DraftContent = "## Goal\n\nBuild feature A.\n"
	if err := store.Update(p); err != nil {
		t.Fatal(err)
	}

	tool := NewEditPlanTool(store)
	args := []byte(`{"old_string": "feature A", "new_string": "feature B"}`)
	result, err := tool.Execute(context.Background(), args, Context{SessionID: sid})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(result.Output, "replaced 1 occurrence") {
		t.Fatalf("got: %s", result.Output)
	}

	updated, _ := store.GetBySessionID(string(sid))
	if !strings.Contains(updated.DraftContent, "feature B") {
		t.Fatalf("draft not updated: %q", updated.DraftContent)
	}
}

func TestEditPlanTool_RejectsDuplicateMatch(t *testing.T) {
	store, sid := testPlanStore(t)
	p, _ := store.GetBySessionID(string(sid))
	p.DraftContent = "foo bar foo\n"
	if err := store.Update(p); err != nil {
		t.Fatal(err)
	}

	_, err := NewEditPlanTool(store).Execute(context.Background(), []byte(`{"old_string":"foo","new_string":"baz"}`), Context{SessionID: sid})
	if err == nil || !strings.Contains(err.Error(), "2 times") {
		t.Fatalf("expected duplicate match error, got: %v", err)
	}
}

func TestEditPlanTool_NoDraft(t *testing.T) {
	store, sid := testPlanStore(t)
	_, err := NewEditPlanTool(store).Execute(context.Background(), []byte(`{"old_string":"a","new_string":"b"}`), Context{SessionID: sid})
	if err == nil || !strings.Contains(err.Error(), "submit_plan") {
		t.Fatalf("expected no draft error, got: %v", err)
	}
}

func TestFormatNumberedPlanLines(t *testing.T) {
	out, total := formatNumberedPlanLines("line1\nline2\nline3\n", 1, 1)
	if total != 3 {
		t.Fatalf("total=%d", total)
	}
	if !strings.Contains(out, "2\tline2") {
		t.Fatalf("got %q", out)
	}
	if strings.Contains(out, "line3") {
		t.Fatal("limit should exclude line3")
	}
}
