package semantic

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/prasenjeet-symon/minicode/internal/db"
	semindex "github.com/prasenjeet-symon/minicode/internal/semantic/index"
	"github.com/prasenjeet-symon/minicode/internal/semantic/indexer/backend"
)

func buildFixture(t *testing.T, files map[string]string) (string, *Service) {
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
	dbPath := filepath.Join(dir, ".minicode", "t.db")
	if err := os.MkdirAll(filepath.Dir(dbPath), 0o755); err != nil {
		t.Fatal(err)
	}
	database, err := db.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { database.Close() })
	// Precise backends are opt-in now; these fixtures exist to exercise backend
	// behaviour, so they opt in. Explicit disable still wins (see backend.Disabled).
	t.Setenv(backend.EnableEnv, "all")
	svc := NewService(database)
	if _, err := svc.Build(context.Background(), dir, true); err != nil {
		t.Fatal(err)
	}
	return dir, svc
}

// Without a module root the type backend cannot run, and the baseline must survive
// intact. Losing data because a precise backend was unavailable would be worse
// than the imprecision it was meant to fix.
func TestProvenance_DegradesToBaseline(t *testing.T) {
	// Opt in so this tests "no module root → backend cannot run", not the
	// default-off switch (that is TestProvenance_ExplicitOffSwitch).
	t.Setenv(backend.EnableEnv, "all")
	dir, svc := buildFixture(t, map[string]string{
		// No go.mod, so go/packages has no module to load.
		"app/main.go": `package app

func Helper() int { return 1 }

func Caller() int { return Helper() }
`,
	})

	counts, err := svc.IndexStore().SourceCounts(dir)
	if err != nil {
		t.Fatal(err)
	}
	if counts[semindex.SourceTreeSitter] == 0 {
		t.Errorf("baseline facts must survive when the type backend cannot run; counts=%v", counts)
	}
	if counts[semindex.SourceGoTypes] != 0 {
		t.Errorf("type backend should not have produced facts without a module; counts=%v", counts)
	}

	sts, err := svc.IndexStore().BackendStatuses(dir)
	if err != nil {
		t.Fatal(err)
	}
	var found bool
	for _, s := range sts {
		if s.Backend != semindex.SourceGoTypes {
			continue
		}
		found = true
		if s.Available {
			t.Error("backend reported available without a module root")
		}
		if s.Detail == "" {
			t.Error("unavailability must record a reason, so a machine producing weaker results is explainable")
		}
	}
	if !found {
		t.Error("backend status was not recorded at all")
	}
}

// With a module root the type backend takes over the Go files and says so.
func TestProvenance_TypeBackendOverrides(t *testing.T) {
	dir, svc := buildFixture(t, map[string]string{
		"go.mod": "module example.com/prov\n\ngo 1.21\n",
		"app/main.go": `package app

type Store struct{ n int }

func (s *Store) Get() int { return s.n }

func Use() int {
	s := &Store{}
	return s.Get()
}
`,
	})

	sts, err := svc.IndexStore().BackendStatuses(dir)
	if err != nil {
		t.Fatal(err)
	}
	var available bool
	for _, s := range sts {
		if s.Backend == semindex.SourceGoTypes && s.Available {
			available = true
			if s.FilesCovered == 0 {
				t.Error("an available backend that covered no files is a silent failure")
			}
		}
	}
	if !available {
		t.Skip("go toolchain unavailable in this environment")
	}

	counts, err := svc.IndexStore().SourceCounts(dir)
	if err != nil {
		t.Fatal(err)
	}
	if counts[semindex.SourceGoTypes] == 0 {
		t.Errorf("Go files should carry type-checked facts; counts=%v", counts)
	}

	// The method call through a locally constructed receiver must resolve.
	hits, err := svc.Search(context.Background(), Query{Directory: dir, Text: "Store.Get", Limit: 5})
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) == 0 {
		t.Fatal("Store.Get not indexed")
	}
	callers, err := svc.Callers(context.Background(), SymbolRef{ID: hits[0].ID, Directory: dir}, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(callers) == 0 {
		t.Error("s.Get() should resolve to Store.Get with real type information")
	}
}

// Precise analysis costs real time, so it must be possible to say no even where
// every toolchain is present. A refusal by choice has to be distinguishable from a
// missing dependency, otherwise a deliberately fast index looks like a broken one.
func TestProvenance_ExplicitOffSwitch(t *testing.T) {
	t.Setenv(backend.DisableEnv, "all")

	dir, svc := buildFixture(t, map[string]string{
		"go.mod": "module example.com/off\n\ngo 1.21\n",
		"app/main.go": `package app

func Helper() int { return 1 }

func Caller() int { return Helper() }
`,
	})

	counts, err := svc.IndexStore().SourceCounts(dir)
	if err != nil {
		t.Fatal(err)
	}
	if counts[semindex.SourceTreeSitter] == 0 {
		t.Errorf("the baseline must still index everything; counts=%v", counts)
	}
	if counts[semindex.SourceGoTypes] != 0 {
		t.Errorf("a disabled backend must produce nothing; counts=%v", counts)
	}

	sts, err := svc.IndexStore().BackendStatuses(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range sts {
		if s.Available {
			t.Errorf("%s reported available while disabled", s.Backend)
		}
		if !strings.Contains(s.Detail, backend.DisableEnv) {
			t.Errorf("%s: the reason must say it was switched off, not that something is missing; got %q",
				s.Backend, s.Detail)
		}
	}
}

// Turning one backend off must not affect the others.
func TestProvenance_SelectiveOffSwitch(t *testing.T) {
	t.Setenv(backend.EnableEnv, "all")
	t.Setenv(backend.DisableEnv, "ts-compiler,clang")

	dir, svc := buildFixture(t, map[string]string{
		"go.mod": "module example.com/sel\n\ngo 1.21\n",
		"app/main.go": `package app

func Helper() int { return 1 }

func Caller() int { return Helper() }
`,
	})

	sts, err := svc.IndexStore().BackendStatuses(dir)
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string]semindex.BackendStatus{}
	for _, s := range sts {
		byName[s.Backend] = s
	}
	for _, off := range []string{semindex.SourceTSCompiler, semindex.SourceClang} {
		if s, ok := byName[off]; !ok {
			t.Errorf("%s status not recorded", off)
		} else if !strings.Contains(s.Detail, backend.DisableEnv) {
			t.Errorf("%s should report being switched off; got %q", off, s.Detail)
		}
	}
	// Go was not in the list, so it must have run if the toolchain allows it.
	if s, ok := byName[semindex.SourceGoTypes]; ok && !s.Available && s.Detail != "" &&
		strings.Contains(s.Detail, backend.DisableEnv) {
		t.Error("go-types was disabled even though it was not listed")
	}
}

// Version floors are checked up front so an old toolchain gives an actionable
// reason instead of failing deep inside a helper with a parse error.
func TestBackendVersionHelpers(t *testing.T) {
	if !backend.AtLeast(3, 13, 3, 8) {
		t.Error("3.13 should satisfy a 3.8 floor")
	}
	if backend.AtLeast(2, 7, 3, 8) {
		t.Error("Python 2.7 must not satisfy a 3.8 floor")
	}
	if backend.AtLeast(3, 6, 3, 8) {
		t.Error("3.6 must not satisfy a 3.8 floor")
	}
	if !backend.AtLeast(24, 0, 16, 0) {
		t.Error("node 24 should satisfy a 16 floor")
	}
	// An unparsable version must not be treated as too old: refusing to run because
	// a version string could not be read would be worse than trying.
	if _, _, ok := backend.ToolVersion("definitely-not-a-real-binary-xyz", "--version"); ok {
		t.Error("a missing tool must report ok=false")
	}
}
