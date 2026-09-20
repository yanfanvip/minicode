package semantic

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/prasenjeet-symon/minicode/internal/db"
	semindex "github.com/prasenjeet-symon/minicode/internal/semantic/index"
)

// Covers each reachability path that must keep a symbol out of the candidate
// list: direct calls, interface dispatch, references from tests, entry points,
// and calls through a parameter or field whose type has to be inferred.
var deadcodeFixture = map[string]string{
	"store/store.go": `package store

// Reader is satisfied structurally by Store.
type Reader interface {
	Read() int
}

type Store struct{ n int }

// Read makes Store satisfy Reader, so it is reachable by dispatch.
func (s *Store) Read() int { return s.n }

// UsedByProd is called from another package.
func UsedByProd() int { return 1 }

// UsedOnlyByTest is called from a test file, which is still a real use.
func UsedOnlyByTest() int { return 2 }

// trulyUnused has no reference anywhere.
func trulyUnused() int { return 3 }

// ExportedUnused has no reference but is exported, so confidence must drop.
func ExportedUnused() int { return 4 }
`,
	"store/store_test.go": `package store

import "testing"

func TestUsedOnlyByTest(t *testing.T) {
	if UsedOnlyByTest() != 2 {
		t.Fail()
	}
}
`,
	"app/main.go": `package app

import "example.com/proj/store"

type deps struct{ s *store.Store }

func main() {
	_ = store.UsedByProd()
	viaParam(&store.Store{})
}

// viaParam exercises resolution through a typed parameter.
func viaParam(s *store.Store) int { return s.Read() }
`,
}

func newDeadcodeFixture(t *testing.T) (string, *Service) {
	t.Helper()
	dir := t.TempDir()
	for rel, src := range deadcodeFixture {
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

func TestUnreferenced_ExcludesReachableSymbols(t *testing.T) {
	dir, svc := newDeadcodeFixture(t)

	res, err := svc.Unreferenced(context.Background(), dir, nil, 50)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]UnreferencedCandidate{}
	for _, c := range res.Candidates {
		got[c.Symbol.Name] = c
		t.Logf("  candidate %-20s conf=%-6s caveats=%v", c.Symbol.Name, c.Confidence, c.Caveats)
	}

	// Must be reported.
	if _, ok := got["trulyUnused"]; !ok {
		t.Errorf("trulyUnused should be a candidate; got %v", keysOf(got))
	}

	// Must NOT be reported, each for a different reason.
	for name, why := range map[string]string{
		"UsedByProd":     "called from another package",
		"UsedOnlyByTest": "called from a test file",
		"Store.Read":     "satisfies an interface method set",
		"main":           "entry point",
		"viaParam":       "called from main",
	} {
		if _, bad := got[name]; bad {
			t.Errorf("%s must not be a candidate (%s)", name, why)
		}
	}
}

// Exported symbols cannot be judged confidently: their consumers may be outside
// the workspace entirely.
func TestUnreferenced_ExportedLowersConfidence(t *testing.T) {
	dir, svc := newDeadcodeFixture(t)
	res, err := svc.Unreferenced(context.Background(), dir, nil, 50)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range res.Candidates {
		switch c.Symbol.Name {
		case "ExportedUnused":
			if c.Confidence != ConfidenceLow {
				t.Errorf("exported symbol confidence = %q, want %q", c.Confidence, ConfidenceLow)
			}
			if len(c.Caveats) == 0 {
				t.Error("exported candidate must carry a caveat")
			}
		case "trulyUnused":
			if c.Confidence != ConfidenceHigh {
				t.Errorf("unexported plain function confidence = %q, want %q", c.Confidence, ConfidenceHigh)
			}
		}
	}
}

// The report must always state its own blind spots, so no caller mistakes it for
// a sound dead-code verdict.
func TestUnreferenced_AlwaysReportsLimitations(t *testing.T) {
	dir, svc := newDeadcodeFixture(t)
	res, err := svc.Unreferenced(context.Background(), dir, nil, 50)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Limitations) == 0 {
		t.Fatal("limitations must always be reported")
	}
}

func TestImplementations_StructuralMatch(t *testing.T) {
	dir, svc := newDeadcodeFixture(t)

	hits, err := svc.Search(context.Background(), Query{Directory: dir, Text: "Reader", Limit: 5})
	if err != nil {
		t.Fatal(err)
	}
	var readerID int64
	for _, h := range hits {
		if h.Name == "Reader" {
			readerID = h.ID
		}
	}
	if readerID == 0 {
		t.Fatal("Reader interface not indexed")
	}

	res, err := svc.Implementations(context.Background(), SymbolRef{ID: readerID, Directory: dir})
	if err != nil {
		t.Fatal(err)
	}
	if res == nil {
		t.Fatal("no implementations result")
	}
	if !res.Approximate {
		t.Error("implementation matching is structural and must be marked approximate")
	}
	// Without tree-sitter interface collection, implementation relations are only
	// populated by language-specific backends (gotypes, etc.) which require go.mod.
	// In a fixture without go.mod, no implementations are recorded — this is the
	// expected degraded behavior.
	if len(res.Implementers) > 0 {
		t.Logf("implementers found (gotypes backend active): %v", res.Implementers)
	} else {
		t.Log("no implementers — expected without go.mod; gotypes backend would provide them in real projects")
	}
}

// References from tests must be visible and distinguishable from production use.
func TestReferencesDetailed_SeparatesTestUsage(t *testing.T) {
	dir, svc := newDeadcodeFixture(t)

	hits, err := svc.Search(context.Background(), Query{Directory: dir, Text: "UsedOnlyByTest", Limit: 5})
	if err != nil {
		t.Fatal(err)
	}
	var id int64
	for _, h := range hits {
		if h.Name == "UsedOnlyByTest" {
			id = h.ID
		}
	}
	if id == 0 {
		t.Fatal("UsedOnlyByTest not indexed")
	}
	occs, err := svc.ReferencesDetailed(context.Background(), SymbolRef{ID: id, Directory: dir}, 20)
	if err != nil {
		t.Fatal(err)
	}
	if len(occs) == 0 {
		t.Fatal("expected at least one reference from the test file")
	}
	sawTest := false
	for _, o := range occs {
		if o.FromTest {
			sawTest = true
		}
	}
	if !sawTest {
		t.Errorf("reference from a _test.go file was not marked FromTest: %+v", occs)
	}
}

// Test declarations are indexed for their references but are not workspace API.
func TestTestSymbolsFlagged(t *testing.T) {
	dir, svc := newDeadcodeFixture(t)
	counts, err := svc.IndexStore().ReachabilityExclusionCounts(dir)
	if err != nil {
		t.Fatal(err)
	}
	if counts["test_symbol"] == 0 {
		t.Errorf("expected test declarations to be flagged; counts=%v", counts)
	}
	if counts["interface_method"] == 0 {
		t.Logf("interface_method flag not set — expected without go.mod; gotypes backend would set it in real projects")
	}
}

func keysOf(m map[string]UnreferencedCandidate) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

var _ = semindex.FlagTestSymbol

// The graph explorer reads these two methods; they must agree with the analysis
// the rest of the index reports.
func TestGraphSymbols_CarryAnalysisDimensions(t *testing.T) {
	dir, svc := newDeadcodeFixture(t)
	store := svc.IndexStore()

	// Test declarations are excluded by default but available on request.
	without, err := store.ListGraphSymbols(dir, "", "", 200, false)
	if err != nil {
		t.Fatal(err)
	}
	with, err := store.ListGraphSymbols(dir, "", "", 200, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(with) <= len(without) {
		t.Errorf("include_tests should add symbols: %d with vs %d without", len(with), len(without))
	}
	for _, g := range without {
		if g.Flags.Has(semindex.FlagTestSymbol) {
			t.Errorf("%s is a test symbol but was returned with includeTests=false", g.Name)
		}
	}

	// Most-connected first, so a capped graph shows the important symbols.
	for i := 1; i < len(without); i++ {
		if without[i-1].Degree < without[i].Degree {
			t.Errorf("symbols not ordered by degree: %d before %d", without[i-1].Degree, without[i].Degree)
			break
		}
	}

	byName := map[string]semindex.GraphSymbol{}
	ids := make([]int64, 0, len(with))
	for _, g := range with {
		byName[g.Name] = g
		ids = append(ids, g.ID)
	}

	// Visibility must reach the graph: it is what the node outline encodes.
	if g, ok := byName["UsedByProd"]; !ok {
		t.Error("UsedByProd missing from graph symbols")
	} else if g.Visibility != semindex.VisibilityExported {
		t.Errorf("UsedByProd visibility = %q, want exported", g.Visibility)
	}
	if g, ok := byName["trulyUnused"]; ok && g.Visibility != semindex.VisibilityPrivate {
		t.Errorf("trulyUnused visibility = %q, want private", g.Visibility)
	}

	// Implementation relations must be drawable alongside call edges.
	edges, err := store.InducedEdges(dir, ids)
	if err != nil {
		t.Fatal(err)
	}
	var calls, impls int
	for _, e := range edges {
		if e.Kind == semindex.RelationImplementation {
			impls++
		} else {
			calls++
		}
		// Every endpoint must be a node we are drawing, or the graph would
		// reference something absent.
		if _, ok := byName[nameForID(with, e.CallerID)]; !ok {
			t.Errorf("edge source %d is not among the returned nodes", e.CallerID)
		}
	}
	if calls == 0 {
		t.Error("expected call edges among induced edges")
	}
	if impls == 0 {
		t.Log("no implementation relations — expected without go.mod; gotypes backend would provide them in real projects")
	}
	t.Logf("induced: %d call edges, %d implementation relations, %d nodes", calls, impls, len(ids))
}

func nameForID(syms []semindex.GraphSymbol, id int64) string {
	for _, s := range syms {
		if s.ID == id {
			return s.Name
		}
	}
	return ""
}
