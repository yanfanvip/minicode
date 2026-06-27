package callgraph_test

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/prasenjeet-symon/minicode/internal/callgraph"
	"github.com/prasenjeet-symon/minicode/internal/db"
)

func openTestDB(t *testing.T) *db.DB {
	t.Helper()
	path := filepath.Join(t.TempDir(), "test.db")
	database, err := db.Open(path)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { database.Close() })
	return database
}

func TestBuilderOnMinicodeModule(t *testing.T) {
	root := filepath.Join("..", "..")
	absRoot, err := filepath.Abs(root)
	if err != nil {
		t.Fatal(err)
	}

	store := callgraph.NewStore(openTestDB(t))
	b := callgraph.NewBuilder(store, absRoot)
	result, err := b.Run(context.Background())
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if result.FilesProcessed == 0 {
		t.Fatal("expected files processed")
	}
	if result.NodesUpserted == 0 {
		t.Fatal("expected nodes upserted")
	}

	nodes, edges, err := store.Stats(absRoot)
	if err != nil {
		t.Fatal(err)
	}
	if nodes == 0 {
		t.Error("expected nodes in store")
	}
	t.Logf("files=%d nodes=%d edges=%d store_nodes=%d store_edges=%d errors=%d",
		result.FilesProcessed, result.NodesUpserted, result.EdgesAdded, nodes, edges, len(result.Errors))
}

func TestExtractGoFile(t *testing.T) {
	root := filepath.Join("..", "..")
	absRoot, err := filepath.Abs(root)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(absRoot, "internal", "callgraph", "store.go")
	fs, err := callgraph.ExtractFile(path, absRoot)
	if err != nil {
		t.Fatal(err)
	}
	if fs == nil {
		t.Fatal("nil file symbols")
	}
	if len(fs.Defs) == 0 {
		t.Fatal("expected definitions")
	}
	hasUpsert := false
	for _, d := range fs.Defs {
		if d.Symbol == "UpsertNode" || strings.HasSuffix(d.Symbol, ".UpsertNode") {
			hasUpsert = true
			break
		}
	}
	if !hasUpsert {
		t.Error("expected UpsertNode definition")
	}
}
