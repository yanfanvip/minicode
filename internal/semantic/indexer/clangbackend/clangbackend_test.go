package clangbackend

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/prasenjeet-symon/minicode/internal/semantic/indexer/backend"
)

func indexFixture(t *testing.T, files map[string]string) *backend.Result {
	t.Helper()
	dir := t.TempDir()
	for rel, src := range files {
		p := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if av := Available(dir); !av.OK {
		t.Skipf("clang unavailable: %s", av.Reason)
	}
	res, err := Index(context.Background(), dir)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func hasSymbol(res *backend.Result, name string) bool {
	for _, s := range res.Symbols {
		if s.Name == name {
			return true
		}
	}
	return false
}

func symbolByName(res *backend.Result, name string) (backend.Symbol, bool) {
	for _, s := range res.Symbols {
		if s.Name == name {
			return s, true
		}
	}
	return backend.Symbol{}, false
}

func hasRef(res *backend.Result, from, to string) bool {
	for _, r := range res.References {
		if r.FromSymbol == from && r.ToSymbol == to {
			return true
		}
	}
	return false
}

func TestAvailable_NeedsSourcesAndClang(t *testing.T) {
	if av := Available(t.TempDir()); av.OK {
		t.Error("expected unavailable with no C/C++ sources")
	} else if av.Reason == "" {
		t.Error("unavailability must carry a reason")
	}
}

// Fields carry their type and members are qualified by the record, which is what
// makes a chained access resolvable at all.
func TestMembersQualifiedWithTypes(t *testing.T) {
	res := indexFixture(t, map[string]string{"a.cpp": `struct Store {
    int n;
    int get() const { return n; }
};
int use(Store& s) { return s.get(); }
`})
	if !hasSymbol(res, "Store") {
		t.Errorf("record missing; symbols=%+v", res.Symbols)
	}
	f, ok := symbolByName(res, "Store.n")
	if !ok {
		t.Error("field must be qualified as Store.n")
	} else if f.TypeRef != "int" {
		t.Errorf("field type = %q, want int", f.TypeRef)
	}
	if !hasSymbol(res, "Store.get") {
		t.Error("method must be qualified as Store.get")
	}
	if !hasRef(res, "use", "Store.get") {
		t.Errorf("s.get() must resolve to Store.get; refs=%+v", res.References)
	}
}

// Locals are declarations but not workspace symbols, the same rule every backend
// applies. Without an explicit in-function check these leaked in.
func TestFunctionLocalsExcluded(t *testing.T) {
	res := indexFixture(t, map[string]string{"a.cpp": `int g = 1;
int fn() {
    int localOnly = 2;
    return localOnly + g;
}
`})
	if hasSymbol(res, "localOnly") {
		t.Error("a function local must not become a workspace symbol")
	}
	if !hasSymbol(res, "g") {
		t.Error("a translation-unit variable must be indexed")
	}
}

// clang omits a location whenever it repeats. Treating that as unknown dropped
// everything after the first declaration in each file.
func TestRepeatedLocationsResolved(t *testing.T) {
	res := indexFixture(t, map[string]string{"a.cpp": `int one() { return 1; }
int two() { return 2; }
int three() { return 3; }
int four() { return 4; }
`})
	for _, name := range []string{"one", "two", "three", "four"} {
		if !hasSymbol(res, name) {
			t.Errorf("%s missing: locations that repeat must inherit the previous file", name)
		}
	}
}

// Without a compilation database the flags are guessed, and that has to be said.
func TestMissingCompileDBIsReported(t *testing.T) {
	res := indexFixture(t, map[string]string{"a.cpp": "int fn() { return 0; }\n"})
	if !res.Degraded {
		t.Error("a run with no compile_commands.json must be marked degraded")
	}
	joined := strings.Join(res.Errors, " ")
	if !strings.Contains(joined, "compile_commands.json") {
		t.Errorf("the reason must name the missing database; errors=%v", res.Errors)
	}
}

// Only project files are indexed; system headers are not ours to claim.
func TestSystemHeadersExcluded(t *testing.T) {
	res := indexFixture(t, map[string]string{"a.cpp": `#include <stddef.h>
int fn(size_t n) { return (int)n; }
`})
	for _, s := range res.Symbols {
		if strings.HasPrefix(s.FilePath, "..") || filepath.IsAbs(s.FilePath) {
			t.Errorf("symbol from outside the project: %s at %s", s.Name, s.FilePath)
		}
	}
	if !hasSymbol(res, "fn") {
		t.Error("the project function must still be indexed")
	}
}
