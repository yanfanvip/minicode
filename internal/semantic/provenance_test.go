package semantic

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/prasenjeet-symon/minicode/internal/db"
	semindex "github.com/prasenjeet-symon/minicode/internal/semantic/index"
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
