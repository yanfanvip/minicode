package tool

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/prasenjeet-symon/minicode/internal/db"
	"github.com/prasenjeet-symon/minicode/internal/plan"
	"github.com/prasenjeet-symon/minicode/internal/session"
)

func setupPlanStore(t *testing.T) (*db.DB, *plan.Store) {
	t.Helper()
	database, err := db.Open(filepath.Join(t.TempDir(), "plan.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close() })
	return database, plan.NewStore(database)
}

func seedPlan(t *testing.T, database *db.DB, store *plan.Store, sessionID, draft string) *plan.Plan {
	t.Helper()
	sessStore := session.NewStore(database)
	if err := sessStore.Create(&session.Session{
		ID:        session.SessionID(sessionID),
		ProjectID: "proj",
		Directory: t.TempDir(),
		Title:     "test session",
		CreatedAt: 1,
		UpdatedAt: 1,
	}); err != nil {
		t.Fatal(err)
	}

	p := &plan.Plan{
		ID:           "plan_" + sessionID,
		SessionID:    sessionID,
		ProjectID:    "proj",
		Directory:    t.TempDir(),
		Title:        "Test Plan",
		Status:       plan.StatusOpen,
		DraftContent: draft,
		CreatedAt:    1,
		UpdatedAt:    1,
	}
	if err := store.Create(p); err != nil {
		t.Fatal(err)
	}
	return p
}

// The plan draft is user/model-authored free text with no per-tool size cap of
// its own, so a large draft must still go through the same output-limit
// truncation every other read-like tool applies (read/grep/glob/doc_retrieve/
// callgraph) — otherwise read_plan is the one path that can dump unbounded
// bytes back into context.
func TestReadPlanTool_TruncatesLargeDraft(t *testing.T) {
	database, store := setupPlanStore(t)
	sessionID := "sess-1"

	// Build a draft comfortably larger than MaxToolOutputBytes with many short
	// lines, so no offset/limit is needed to trigger the overflow.
	var b strings.Builder
	line := "this is a line of plan content that repeats to build up size\n"
	for b.Len() < MaxToolOutputBytes*2 {
		b.WriteString(line)
	}
	draft := b.String()
	seedPlan(t, database, store, sessionID, draft)

	rt := NewReadPlanTool(store)
	res, err := rt.Execute(nil, json.RawMessage(`{}`), Context{SessionID: session.SessionID(sessionID)})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Output) > MaxToolOutputBytes+200 {
		t.Fatalf("read_plan output not truncated: got %d bytes, want <= ~%d", len(res.Output), MaxToolOutputBytes)
	}
	if !strings.Contains(res.Output, "output truncated") {
		t.Fatalf("expected truncation marker in output, got tail: %q", tail(res.Output, 200))
	}
}

func TestReadPlanTool_StringLineNumbers(t *testing.T) {
	database, store := setupPlanStore(t)
	sessionID := "sess-str"
	seedPlan(t, database, store, sessionID, "alpha\nbeta\ngamma\n")

	rt := NewReadPlanTool(store)
	res, err := rt.Execute(nil, json.RawMessage(`{"offset":"1","limit":"1"}`), Context{SessionID: session.SessionID(sessionID)})
	if err != nil {
		t.Fatalf("string offset/limit should be accepted: %v", err)
	}
	if !strings.Contains(res.Output, "beta") {
		t.Fatalf("expected beta in output, got %q", res.Output)
	}
	if strings.Contains(res.Output, "alpha") {
		t.Fatalf("offset=1 should skip alpha, got %q", res.Output)
	}
}

func tail(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[len(s)-n:]
}
