package pipeline

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"testing"

	"github.com/prasenjeet-symon/minicode/internal/callgraph"
	"github.com/prasenjeet-symon/minicode/internal/db"
	semindex "github.com/prasenjeet-symon/minicode/internal/semantic/index"
	"github.com/prasenjeet-symon/minicode/internal/semantic/indexer/treesitter"
)

// A few packages with methods, same-named symbols across packages, and
// cross-package calls, so resolution exercises the package, method and
// any-package fallback lookups.
var scopeFixture = map[string]string{
	"pkga/a.go": `package pkga

type Store struct{ n int }

func (s *Store) Save() int { return s.n }

func Helper() int { return 1 }

func Shared() int { return Helper() }

func RunA() int {
	s := &Store{}
	return s.Save() + Helper() + Shared()
}
`,
	"pkgb/b.go": `package pkgb

type Store struct{ m int }

func (s *Store) Save() int { return s.m }

func Shared() int { return 2 }

func RunB() int {
	s := &Store{}
	return s.Save() + Shared() + Helper()
}

func Helper() int { return 3 }
`,
	"main.go": `package main

func main() {
	_ = top()
}

func top() int { return helperTop() }

func helperTop() int { return 0 }
`,
}

func newScopeIndex(t *testing.T) (string, *semindex.Store) {
	t.Helper()
	dir := t.TempDir()
	for rel, src := range scopeFixture {
		path := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	dbPath := filepath.Join(dir, ".minicode", "test.db")
	if err := os.MkdirAll(filepath.Dir(dbPath), 0o755); err != nil {
		t.Fatal(err)
	}
	database, err := db.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { database.Close() })

	idx := semindex.NewStore(database)
	p := NewPipeline(idx, callgraph.NewStore(database))
	if _, err := p.Run(context.Background(), dir, true); err != nil {
		t.Fatal(err)
	}
	return dir, idx
}

func normalizeCalls(calls []semindex.CallRecord) []string {
	out := make([]string, 0, len(calls))
	for _, c := range calls {
		out = append(out, fmt.Sprintf("%d->%d %s %s:%d", c.CallerSymbolID, c.CalleeSymbolID, c.CallType, c.FilePath, c.Line))
	}
	sort.Strings(out)
	return out
}

// LoadSymbolMapForRefs must resolve a file's calls identically to the full
// workspace map; it exists purely to avoid the whole-table scan per save.
func TestResolutionScope_MatchesFullSymbolMap(t *testing.T) {
	dir, idx := newScopeIndex(t)

	full, err := idx.LoadSymbolMap(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(full) == 0 {
		t.Fatal("expected indexed symbols")
	}

	totalCalls := 0
	for rel := range scopeFixture {
		abs := filepath.Join(dir, filepath.FromSlash(rel))
		fs, _, err := treesitter.Extract(abs, dir)
		if err != nil {
			t.Fatalf("extract %s: %v", rel, err)
		}
		if fs == nil {
			t.Fatalf("no symbols for %s", rel)
		}

		packages, names := treesitter.ResolutionScope(fs)
		bounded, err := idx.LoadSymbolMapForRefs(dir, packages, names)
		if err != nil {
			t.Fatalf("bounded load %s: %v", rel, err)
		}
		if len(bounded) > len(full) {
			t.Errorf("%s: bounded map (%d) larger than full map (%d)", rel, len(bounded), len(full))
		}

		wantCalls := normalizeCalls(treesitter.ResolveCalls(dir, fs, full))
		gotCalls := normalizeCalls(treesitter.ResolveCalls(dir, fs, bounded))
		totalCalls += len(wantCalls)

		if len(gotCalls) != len(wantCalls) {
			t.Fatalf("%s: bounded produced %d calls, full produced %d\n bounded=%v\n full=%v",
				rel, len(gotCalls), len(wantCalls), gotCalls, wantCalls)
		}
		for i := range wantCalls {
			if gotCalls[i] != wantCalls[i] {
				t.Fatalf("%s: call %d = %q, want %q", rel, i, gotCalls[i], wantCalls[i])
			}
		}
	}
	if totalCalls == 0 {
		t.Fatal("fixture produced no call edges, so the comparison proved nothing")
	}
	t.Logf("compared %d resolved call edges across %d files", totalCalls, len(scopeFixture))
}

// Resolution must not depend on Go map iteration order.
func TestSymbolResolver_Deterministic(t *testing.T) {
	dir, idx := newScopeIndex(t)
	full, err := idx.LoadSymbolMap(dir)
	if err != nil {
		t.Fatal(err)
	}
	abs := filepath.Join(dir, filepath.FromSlash("pkgb/b.go"))
	fs, _, err := treesitter.Extract(abs, dir)
	if err != nil {
		t.Fatal(err)
	}

	first := normalizeCalls(treesitter.ResolveCalls(dir, fs, full))
	if len(first) == 0 {
		t.Fatal("expected call edges for pkgb/b.go")
	}
	for i := 0; i < 25; i++ {
		got := normalizeCalls(treesitter.ResolveCalls(dir, fs, full))
		if len(got) != len(first) {
			t.Fatalf("run %d produced %d calls, want %d", i, len(got), len(first))
		}
		for j := range first {
			if got[j] != first[j] {
				t.Fatalf("run %d call %d = %q, want %q", i, j, got[j], first[j])
			}
		}
	}
}
