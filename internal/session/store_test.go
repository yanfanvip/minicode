package session

import (
	"path/filepath"
	"testing"

	"github.com/prasenjeet-symon/minicode/internal/db"
)

func TestStore_List_ExcludesPlanSessions(t *testing.T) {
	database, err := db.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close() })

	store := NewStore(database)
	dir := t.TempDir()
	now := Now()

	buildID := NewSessionID()
	planSessID := NewSessionID()
	breakdownID := NewSessionID()
	linkedID := NewSessionID()

	for _, sess := range []*Session{
		{ID: buildID, ProjectID: dir, Directory: dir, Title: "Coding", SessionType: "build", CreatedAt: now, UpdatedAt: now},
		{ID: planSessID, ProjectID: dir, Directory: dir, Title: "Plan chat", SessionType: "plan", CreatedAt: now, UpdatedAt: now},
		{ID: breakdownID, ProjectID: dir, Directory: dir, Title: "Breakdown: x", SessionType: "breakdown", CreatedAt: now, UpdatedAt: now},
		{ID: linkedID, ProjectID: dir, Directory: dir, Title: "Linked via plan row", SessionType: "build", CreatedAt: now, UpdatedAt: now},
	} {
		if err := store.Create(sess); err != nil {
			t.Fatal(err)
		}
	}

	if _, err := database.Exec(
		`INSERT INTO plan (id, session_id, project_id, directory, title, status, model, draft_content, compaction_summary, breakdown_status, breakdown_warnings, archived_at, time_created, time_updated)
		 VALUES (?, ?, ?, ?, ?, 'open', '', '', '', '', '', 0, ?, ?)`,
		"pln_test", linkedID, dir, dir, "My plan", now, now,
	); err != nil {
		t.Fatal(err)
	}

	got, err := store.List(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 {
		t.Fatalf("expected 1 coding session, got %d", len(got))
	}
	if got[0].ID != buildID {
		t.Fatalf("got session %q, want %q", got[0].ID, buildID)
	}
}
