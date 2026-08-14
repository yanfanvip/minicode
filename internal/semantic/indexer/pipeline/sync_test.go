package pipeline

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/prasenjeet-symon/minicode/internal/callgraph"
	"github.com/prasenjeet-symon/minicode/internal/db"
	semindex "github.com/prasenjeet-symon/minicode/internal/semantic/index"
)

func newSyncTestPipeline(t *testing.T) (*Pipeline, string) {
	t.Helper()
	work := t.TempDir()
	dbPath := filepath.Join(work, ".minicode", "index.db")
	if err := os.MkdirAll(filepath.Dir(dbPath), 0o755); err != nil {
		t.Fatal(err)
	}
	database, err := db.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close() })
	return NewPipeline(semindex.NewStore(database), callgraph.NewStore(database)), work
}

func writeGo(t *testing.T, dir, rel, body string) string {
	t.Helper()
	path := filepath.Join(dir, rel)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

// touchLater makes a file's mtime unambiguously newer than any recorded index time,
// so the test does not depend on how fast it runs.
func touchLater(t *testing.T, path string) {
	t.Helper()
	later := time.Now().Add(1 * time.Hour)
	if err := os.Chtimes(path, later, later); err != nil {
		t.Fatal(err)
	}
}

func symbolNames(t *testing.T, p *Pipeline, dir string) map[string]bool {
	t.Helper()
	symMap, err := p.Index.LoadSymbolMap(dir)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]bool{}
	for key := range symMap {
		out[key.Name] = true
	}
	return out
}

func TestDetectChanges_CleanAfterBuild(t *testing.T) {
	p, work := newSyncTestPipeline(t)
	writeGo(t, work, "a.go", "package a\n\nfunc Alpha() {}\n")
	ctx := context.Background()

	if _, err := p.Run(ctx, work, true); err != nil {
		t.Fatal(err)
	}
	changes, err := DetectChanges(p.Index, work)
	if err != nil {
		t.Fatal(err)
	}
	if changes.Total() != 0 {
		t.Fatalf("a freshly built index should be clean, got %+v", changes)
	}
}

func TestDetectChanges_SeesAddedModifiedRemoved(t *testing.T) {
	p, work := newSyncTestPipeline(t)
	writeGo(t, work, "a.go", "package a\n\nfunc Alpha() {}\n")
	gonePath := writeGo(t, work, "gone.go", "package a\n\nfunc Gone() {}\n")
	ctx := context.Background()
	if _, err := p.Run(ctx, work, true); err != nil {
		t.Fatal(err)
	}

	// Added.
	writeGo(t, work, "b.go", "package a\n\nfunc Beta() {}\n")
	// Modified.
	touchLater(t, filepath.Join(work, "a.go"))
	// Removed.
	if err := os.Remove(gonePath); err != nil {
		t.Fatal(err)
	}

	changes, err := DetectChanges(p.Index, work)
	if err != nil {
		t.Fatal(err)
	}
	if len(changes.Added) != 1 || changes.Added[0] != "b.go" {
		t.Fatalf("Added = %v, want [b.go]", changes.Added)
	}
	if len(changes.Modified) != 1 || changes.Modified[0] != "a.go" {
		t.Fatalf("Modified = %v, want [a.go]", changes.Modified)
	}
	if len(changes.Removed) != 1 || changes.Removed[0] != "gone.go" {
		t.Fatalf("Removed = %v, want [gone.go]", changes.Removed)
	}
}

func TestSyncChanged_AppliesAllThreeKinds(t *testing.T) {
	p, work := newSyncTestPipeline(t)
	writeGo(t, work, "a.go", "package a\n\nfunc Alpha() {}\n")
	gonePath := writeGo(t, work, "gone.go", "package a\n\nfunc Gone() {}\n")
	ctx := context.Background()
	if _, err := p.Run(ctx, work, true); err != nil {
		t.Fatal(err)
	}
	if got := symbolNames(t, p, work); !got["Gone"] {
		t.Fatalf("expected Gone in the initial index, got %v", got)
	}

	writeGo(t, work, "b.go", "package a\n\nfunc Beta() {}\n")
	writeGo(t, work, "a.go", "package a\n\nfunc AlphaRenamed() {}\n")
	touchLater(t, filepath.Join(work, "a.go"))
	if err := os.Remove(gonePath); err != nil {
		t.Fatal(err)
	}

	res, changes, err := p.SyncChanged(ctx, work)
	if err != nil {
		t.Fatal(err)
	}
	if changes.Total() != 3 {
		t.Fatalf("expected 3 changes, got %+v", changes)
	}
	if res.FilesSynced != 2 || res.FilesRemoved != 1 {
		t.Fatalf("synced=%d removed=%d, want 2 and 1", res.FilesSynced, res.FilesRemoved)
	}

	names := symbolNames(t, p, work)
	if !names["Beta"] {
		t.Errorf("added file's symbol missing: %v", names)
	}
	if !names["AlphaRenamed"] {
		t.Errorf("modified file's new symbol missing: %v", names)
	}
	if names["Alpha"] {
		t.Errorf("modified file's old symbol survived: %v", names)
	}
	if names["Gone"] {
		t.Errorf("deleted file's symbol survived: %v", names)
	}

	// Applying the sync must leave the index clean, or every later check redoes it.
	after, err := DetectChanges(p.Index, work)
	if err != nil {
		t.Fatal(err)
	}
	if after.Total() != 0 {
		t.Fatalf("index still reports changes after syncing: %+v", after)
	}
}

// Syncing a path that no longer exists should forget it, not treat extract as failure.
func TestSyncFiles_MissingPathIsForgotten(t *testing.T) {
	p, work := newSyncTestPipeline(t)
	gone := writeGo(t, work, "gone.go", "package a\n\nfunc Gone() {}\n")
	writeGo(t, work, "keep.go", "package a\n\nfunc Keep() {}\n")
	ctx := context.Background()
	if _, err := p.Run(ctx, work, true); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(gone); err != nil {
		t.Fatal(err)
	}

	res, err := p.SyncFiles(ctx, work, []string{"gone.go", "keep.go"})
	if err != nil {
		t.Fatal(err)
	}
	if res.FilesRemoved != 1 {
		t.Fatalf("FilesRemoved=%d, want 1", res.FilesRemoved)
	}
	if res.FilesSynced != 1 {
		t.Fatalf("FilesSynced=%d, want 1", res.FilesSynced)
	}
	if len(res.Errors) != 0 {
		t.Fatalf("expected no extract errors for missing path, got %v", res.Errors)
	}
	names := symbolNames(t, p, work)
	if names["Gone"] {
		t.Fatalf("Gone symbol should have been forgotten: %v", names)
	}
	if !names["Keep"] {
		t.Fatalf("Keep symbol missing: %v", names)
	}
}

// A file whose extraction yields nothing must still be recorded, or it is reported
// as new on every check forever.
func TestSyncChanged_RecordsSymbollessFile(t *testing.T) {
	p, work := newSyncTestPipeline(t)
	writeGo(t, work, "a.go", "package a\n\nfunc Alpha() {}\n")
	ctx := context.Background()
	if _, err := p.Run(ctx, work, true); err != nil {
		t.Fatal(err)
	}

	writeGo(t, work, "empty.go", "")
	if _, _, err := p.SyncChanged(ctx, work); err != nil {
		t.Fatal(err)
	}
	changes, err := DetectChanges(p.Index, work)
	if err != nil {
		t.Fatal(err)
	}
	if changes.Total() != 0 {
		t.Fatalf("symbol-less file still reported as changed: %+v", changes)
	}
}

// Cross-file resolution inside one batch: b.go calls into a.go, and both are new.
// Syncing them file by file would resolve nothing for whichever came first.
func TestSyncFiles_ResolvesWithinTheBatch(t *testing.T) {
	p, work := newSyncTestPipeline(t)
	writeGo(t, work, "seed.go", "package a\n\nfunc Seed() {}\n")
	ctx := context.Background()
	if _, err := p.Run(ctx, work, true); err != nil {
		t.Fatal(err)
	}

	writeGo(t, work, "callee.go", "package a\n\nfunc Target() {}\n")
	writeGo(t, work, "caller.go", "package a\n\nfunc Caller() {\n\tTarget()\n}\n")

	res, err := p.SyncFiles(ctx, work, []string{"caller.go", "callee.go"})
	if err != nil {
		t.Fatal(err)
	}
	if res.FilesSynced != 2 {
		t.Fatalf("FilesSynced = %d, want 2", res.FilesSynced)
	}
	if res.CallsWritten == 0 {
		t.Fatal("no call edges written; Caller -> Target was not resolved inside the batch")
	}
}

func TestSyncFile_RemovesVanishedFile(t *testing.T) {
	p, work := newSyncTestPipeline(t)
	writeGo(t, work, "a.go", "package a\n\nfunc Alpha() {}\n")
	path := writeGo(t, work, "b.go", "package a\n\nfunc Beta() {}\n")
	ctx := context.Background()
	if _, err := p.Run(ctx, work, true); err != nil {
		t.Fatal(err)
	}

	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := p.SyncFile(ctx, work, "b.go"); err != nil {
		t.Fatal(err)
	}
	if names := symbolNames(t, p, work); names["Beta"] {
		t.Fatalf("Beta survived deletion of its file: %v", names)
	}
	changes, err := DetectChanges(p.Index, work)
	if err != nil {
		t.Fatal(err)
	}
	if changes.Total() != 0 {
		t.Fatalf("index not clean after syncing a deletion: %+v", changes)
	}
}

// The agent's own edits go through SyncFile; the index must be clean afterwards so
// a later "check for updates" does not re-do the same work.
func TestSyncFile_LeavesIndexClean(t *testing.T) {
	p, work := newSyncTestPipeline(t)
	writeGo(t, work, "a.go", "package a\n\nfunc Alpha() {}\n")
	ctx := context.Background()
	if _, err := p.Run(ctx, work, true); err != nil {
		t.Fatal(err)
	}

	writeGo(t, work, "a.go", "package a\n\nfunc Alpha() {}\n\nfunc Added() {}\n")
	touchLater(t, filepath.Join(work, "a.go"))
	if err := p.SyncFile(ctx, work, "a.go"); err != nil {
		t.Fatal(err)
	}

	if names := symbolNames(t, p, work); !names["Added"] {
		t.Fatalf("new symbol missing after SyncFile: %v", names)
	}
	changes, err := DetectChanges(p.Index, work)
	if err != nil {
		t.Fatal(err)
	}
	if changes.Total() != 0 {
		t.Fatalf("SyncFile left the index looking stale: %+v", changes)
	}
}

func TestNormalizeRelPaths(t *testing.T) {
	// t.TempDir is absolute on every platform; a hand-written "/work/proj" is not
	// absolute on Windows, so filepath.IsAbs would not treat it as one.
	dir := t.TempDir()
	got := normalizeRelPaths(dir, []string{
		"a.go",
		"a.go", // duplicate
		filepath.Join(dir, "sub", "b.go"),
		"./c.go",
		"",
		".",
	})
	want := []string{"a.go", "sub/b.go", "c.go"}
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("got %v, want %v", got, want)
		}
	}
}
