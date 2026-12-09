package semindex

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/prasenjeet-symon/minicode/internal/callgraph"
	"github.com/prasenjeet-symon/minicode/internal/db"
	"github.com/prasenjeet-symon/minicode/internal/paths"
)

func openTestStore(t *testing.T) (*Store, string) {
	t.Helper()
	dir := t.TempDir()
	dbPath := filepath.Join(dir, ".minicode", "test.db")
	if err := os.MkdirAll(filepath.Dir(dbPath), 0o755); err != nil {
		t.Fatal(err)
	}
	database, err := db.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close() })
	return NewStore(database), dir
}

func TestSearchSymbols_Ranking(t *testing.T) {
	store, workspace := openTestStore(t)
	records := []SymbolRecord{
		{Directory: workspace, Language: "go", Package: "main", Name: "RunLoop", QualifiedName: "main.RunLoop", Kind: callgraph.KindFunction, FilePath: "internal/agent/loop.go", Line: 56},
		{Directory: workspace, Language: "go", Package: "main", Name: "Runner", QualifiedName: "main.Runner", Kind: callgraph.KindType, FilePath: "internal/agent/loop.go", Line: 30},
		{Directory: workspace, Language: "go", Package: "tool", Name: "Run", QualifiedName: "tool.Run", Kind: callgraph.KindFunction, FilePath: "internal/tool/run.go", Line: 10},
	}
	if err := store.UpsertSymbolsBatch(records); err != nil {
		t.Fatal(err)
	}
	hits, err := store.SearchSymbols(SearchFilter{Directory: workspace, Text: "RunLoop", Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) == 0 || hits[0].Name != "RunLoop" {
		t.Fatalf("expected exact RunLoop first, got %#v", hits)
	}
}

// TestPurgeDirectory_RebuildsFTS guards the purge path: PurgeDirectory drops
// the symbol_search_fts table and its delete trigger to avoid the O(n²)
// per-row FTS delete (each row delete scanned the whole FTS table), then
// recreates both in the same transaction. After a purge the FTS schema must be
// intact — otherwise every symbol insert after a rebuild would fail.
func TestPurgeDirectory_RebuildsFTS(t *testing.T) {
	store, workspace := openTestStore(t)
	rec := SymbolRecord{Directory: workspace, Language: "go", Package: "main", Name: "PurgeProbe", QualifiedName: "main.PurgeProbe", Kind: callgraph.KindFunction, FilePath: "main.go", Line: 1}
	if err := store.UpsertSymbolsBatch([]SymbolRecord{rec}); err != nil {
		t.Fatal(err)
	}
	if hits, err := store.SearchSymbols(SearchFilter{Directory: workspace, Text: "PurgeProbe", Limit: 10}); err != nil || len(hits) != 1 {
		t.Fatalf("pre-purge FTS search: hits=%d err=%v", len(hits), err)
	}

	if err := store.PurgeDirectory(workspace); err != nil {
		t.Fatal(err)
	}
	if hits, err := store.SearchSymbols(SearchFilter{Directory: workspace, Text: "PurgeProbe", Limit: 10}); err != nil || len(hits) != 0 {
		t.Fatalf("post-purge search should be empty: hits=%d err=%v", len(hits), err)
	}

	rec.Name = "AfterPurge"
	rec.QualifiedName = "main.AfterPurge"
	if err := store.UpsertSymbolsBatch([]SymbolRecord{rec}); err != nil {
		t.Fatalf("insert after purge (FTS trigger rebuilt): %v", err)
	}
	if hits, err := store.SearchSymbols(SearchFilter{Directory: workspace, Text: "AfterPurge", Limit: 10}); err != nil || len(hits) != 1 {
		t.Fatalf("post-purge FTS search: hits=%d err=%v", len(hits), err)
	}
}

func TestUpsertCallsBatch(t *testing.T) {
	store, workspace := openTestStore(t)
	if err := store.UpsertSymbolsBatch([]SymbolRecord{
		{Directory: workspace, Package: "a", Name: "Foo", QualifiedName: "a.Foo", Kind: callgraph.KindFunction, FilePath: "a.go", Line: 1},
		{Directory: workspace, Package: "b", Name: "Bar", QualifiedName: "b.Bar", Kind: callgraph.KindFunction, FilePath: "b.go", Line: 1},
	}); err != nil {
		t.Fatal(err)
	}
	keys, err := store.LoadSymbolMap(workspace)
	if err != nil {
		t.Fatal(err)
	}
	caller := keys[SymbolKey{Package: "a", Name: "Foo"}]
	callee := keys[SymbolKey{Package: "b", Name: "Bar"}]
	if err := store.UpsertCallsBatch([]CallRecord{
		{Directory: workspace, CallerSymbolID: caller, CalleeSymbolID: callee, CallType: callgraph.CallDirect, FilePath: "a.go", Line: 2},
	}); err != nil {
		t.Fatal(err)
	}
	_, callees, err := store.CalleesOf(caller, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(callees) != 1 || callees[0].Name != "Bar" {
		t.Fatalf("expected Bar callee, got %#v", callees)
	}
	_ = paths.StateRoot(workspace)
}
