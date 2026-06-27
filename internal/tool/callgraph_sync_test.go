package tool

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/prasenjeet-symon/minicode/internal/callgraph"
	"github.com/prasenjeet-symon/minicode/internal/db"
)

func TestSyncCallGraphAfterWrite(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "main.go")
	src := []byte("package main\n\nfunc Alpha() {}\n")
	if err := os.WriteFile(path, src, 0o644); err != nil {
		t.Fatal(err)
	}

	dbPath := filepath.Join(dir, "test.db")
	database, err := db.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { database.Close() })
	store := callgraph.NewStore(database)

	synced := ""
	tctx := Context{
		SessionDir: dir,
		SyncCallGraph: func(relPath string) error {
			synced = relPath
			return callgraph.SyncFileIfSource(store, dir, relPath)
		},
	}
	SyncCallGraphAfterWrite(tctx, path)
	if synced != "main.go" {
		t.Fatalf("sync path: got %q want main.go", synced)
	}

	nodes, _, err := store.Stats(dir)
	if err != nil {
		t.Fatal(err)
	}
	if nodes == 0 {
		t.Fatal("expected nodes after auto sync")
	}
}

func TestSyncCallGraphAfterWriteSkipsWhenUnset(t *testing.T) {
	SyncCallGraphAfterWrite(Context{SessionDir: t.TempDir()}, "/tmp/main.go")
}

func TestSyncCallGraphAfterBashUsesBatch(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "main.go")
	if err := os.WriteFile(path, []byte("package main\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	batch := 0
	tctx := Context{
		SessionDir: dir,
		SyncCallGraphBatch: func(paths []string) error {
			if len(paths) != 1 || paths[0] != "main.go" {
				t.Fatalf("batch paths: got %v", paths)
			}
			batch++
			return nil
		},
	}
	SyncCallGraphAfterBash(tctx, time.Now().Add(-time.Second))
	if batch != 1 {
		t.Fatalf("expected batch sync, got %d", batch)
	}
}
