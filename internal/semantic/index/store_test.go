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
