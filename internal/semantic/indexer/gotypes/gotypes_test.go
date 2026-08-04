package gotypes

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/prasenjeet-symon/minicode/internal/semantic/indexer/backend"
)

// The fixture is stdlib-only on purpose: type checking needs dependencies to be
// resolvable, and a test that reaches the network is not a test.
func writeModule(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	files["go.mod"] = "module example.com/fixture\n\ngo 1.21\n"
	for rel, src := range files {
		p := filepath.Join(dir, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(src), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

func TestAvailable_RequiresModuleRoot(t *testing.T) {
	// A directory with no go.mod anywhere above it cannot be type-checked, and the
	// reason has to be reported rather than surfacing as an empty result.
	bare := t.TempDir()
	if av := Available(bare); av.OK {
		t.Errorf("expected unavailable without go.mod, got OK")
	} else if av.Reason == "" {
		t.Error("unavailability must carry a reason")
	}

	mod := writeModule(t, map[string]string{"a.go": "package fixture\n"})
	if av := Available(mod); !av.OK {
		t.Errorf("expected available for a module root, got %q", av.Reason)
	}
}

func indexFixture(t *testing.T, files map[string]string) *backend.Result {
	t.Helper()
	dir := writeModule(t, files)
	if av := Available(dir); !av.OK {
		t.Skipf("go toolchain unavailable: %s", av.Reason)
	}
	res, err := Index(context.Background(), dir)
	if err != nil {
		t.Fatalf("index: %v", err)
	}
	return res
}

func hasSymbol(res *backend.Result, pkg, name string) bool {
	for _, s := range res.Symbols {
		if s.Package == pkg && s.Name == name {
			return true
		}
	}
	return false
}

func refExists(res *backend.Result, fromSym, toSym string) bool {
	for _, r := range res.References {
		if r.FromSymbol == fromSym && r.ToSymbol == toSym {
			return true
		}
	}
	return false
}

// This is the whole point of the backend: satisfaction is decided by method sets,
// so a type whose method merely shares a name does NOT implement the interface.
// Structural name matching cannot tell these apart.
func TestIndex_InterfaceSatisfactionIsExact(t *testing.T) {
	res := indexFixture(t, map[string]string{
		"a.go": `package fixture

type Reader interface {
	Read(p []byte) (int, error)
}

// Real satisfies Reader.
type Real struct{}

func (Real) Read(p []byte) (int, error) { return 0, nil }

// Lookalike has a Read method with the wrong signature, so it does not satisfy
// Reader even though the name matches.
type Lookalike struct{}

func (Lookalike) Read() string { return "" }
`,
	})

	var realMatched, lookalikeMatched bool
	for _, im := range res.Implementations {
		if im.IfaceName != "Reader" {
			continue
		}
		switch im.TypeName {
		case "Real":
			realMatched = true
		case "Lookalike":
			lookalikeMatched = true
		}
	}
	if !realMatched {
		t.Errorf("Real should satisfy Reader; got %+v", res.Implementations)
	}
	if lookalikeMatched {
		t.Error("Lookalike must not satisfy Reader: the signature differs, which is exactly what name matching gets wrong")
	}
}

// A reference from a package-level initializer belongs to the declared name.
// Attributing it to nothing dropped a whole class of references and then reported
// the callee as unreferenced with high confidence.
func TestIndex_PackageLevelInitializerReferences(t *testing.T) {
	res := indexFixture(t, map[string]string{
		"a.go": `package fixture

type Config struct{ Text string }

// Registry is built at package level, so the call below sits in no function.
var Registry = Config{Text: helper()}

var Direct = helper()

func helper() string { return "x" }
`,
	})

	if !refExists(res, "Registry", "helper") {
		t.Errorf("reference from a composite-literal initializer was dropped; refs=%+v", res.References)
	}
	if !refExists(res, "Direct", "helper") {
		t.Errorf("reference from a plain var initializer was dropped; refs=%+v", res.References)
	}
}

// Methods carry their receiver, matching the shape the baseline already stores, and
// chained access resolves because the types are real.
func TestIndex_MethodsQualifiedAndChainsResolved(t *testing.T) {
	res := indexFixture(t, map[string]string{
		"a.go": `package fixture

type Inner struct{}

func (Inner) Deep() int { return 1 }

type Outer struct{ In Inner }

func (o Outer) Call() int {
	return o.In.Deep()
}
`,
	})

	if !hasSymbol(res, "fixture", "Inner.Deep") {
		t.Errorf("method should be qualified by its receiver; symbols=%+v", res.Symbols)
	}
	if !hasSymbol(res, "fixture", "Outer.Call") {
		t.Error("method Outer.Call missing")
	}
	// o.In.Deep() is a two-level chain; tree-sitter could not resolve it without
	// knowing the field type.
	if !refExists(res, "Outer.Call", "Inner.Deep") {
		t.Errorf("chained access o.In.Deep() did not resolve; refs=%+v", res.References)
	}
}

// Locals are declarations but not workspace symbols, same rule as the baseline.
func TestIndex_LocalsExcluded(t *testing.T) {
	res := indexFixture(t, map[string]string{
		"a.go": `package fixture

var PackageLevel = 1

func Fn() int {
	localOnly := 2
	return localOnly + PackageLevel
}
`,
	})
	if hasSymbol(res, "fixture", "localOnly") {
		t.Error("a function local must not become a workspace symbol")
	}
	if !hasSymbol(res, "fixture", "PackageLevel") {
		t.Error("a package-level variable must be indexed")
	}
}

// Reads and writes must be distinguishable, since that is what the SCIP
// WriteAccess role encodes.
func TestIndex_WritesDistinguished(t *testing.T) {
	res := indexFixture(t, map[string]string{
		"a.go": `package fixture

var Counter int

func Bump() {
	Counter = Counter + 1
}
`,
	})
	var sawWrite, sawRead bool
	for _, r := range res.References {
		if r.ToSymbol != "Counter" {
			continue
		}
		if r.IsWrite {
			sawWrite = true
		} else {
			sawRead = true
		}
	}
	if !sawWrite {
		t.Error("assignment target was not recorded as a write")
	}
	if !sawRead {
		t.Error("right-hand-side use was not recorded as a read")
	}
}

// Calls and plain uses are different relationships.
func TestIndex_CallsDistinguishedFromUses(t *testing.T) {
	res := indexFixture(t, map[string]string{
		"a.go": `package fixture

func Target() int { return 1 }

func Caller() int { return Target() }

var Held = Target
`,
	})
	var called, held bool
	for _, r := range res.References {
		if r.ToSymbol != "Target" {
			continue
		}
		if r.FromSymbol == "Caller" && r.IsCall {
			called = true
		}
		if r.FromSymbol == "Held" && !r.IsCall {
			held = true
		}
	}
	if !called {
		t.Error("Target() should be recorded as a call")
	}
	if !held {
		t.Error("taking Target as a value should be recorded as a use, not a call")
	}
}
