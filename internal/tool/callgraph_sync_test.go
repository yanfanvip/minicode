package tool

import (
	"os"
	"path/filepath"
	"testing"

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
