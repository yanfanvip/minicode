package pybackend

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/prasenjeet-symon/minicode/internal/semantic/indexer/backend"
)

func fixture(t *testing.T, files map[string]string) string {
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
	return dir
}

func indexFixture(t *testing.T, files map[string]string) *backend.Result {
	t.Helper()
	dir := fixture(t, files)
	if av := Available(dir); !av.OK {
		t.Skipf("python unavailable: %s", av.Reason)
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

func hasRef(res *backend.Result, from, to string) bool {
	for _, r := range res.References {
		if r.FromSymbol == from && r.ToSymbol == to {
			return true
		}
	}
	return false
}

func TestAvailable_NeedsSources(t *testing.T) {
	if av := Available(t.TempDir()); av.OK {
		t.Error("expected unavailable with no .py files")
	} else if av.Reason == "" {
		t.Error("unavailability must carry a reason")
	}
}

// symtable is authoritative about scope, so a function local must never become a
// workspace symbol and reading it must not become a reference.
func TestScopingIsAuthoritative(t *testing.T) {
	res := indexFixture(t, map[string]string{"m.py": `LIMIT = 5

def run():
    tmp = 1
    return tmp + LIMIT
`})
	if hasSymbol(res, "tmp") {
		t.Error("a function local must not be a workspace symbol")
	}
	if !hasSymbol(res, "LIMIT") {
		t.Error("a module-level assignment must be indexed")
	}
	if hasRef(res, "run", "tmp") {
		t.Error("reading a local tells us nothing about project symbols")
	}
	if !hasRef(res, "run", "LIMIT") {
		t.Errorf("the reference to the module global was dropped; refs=%+v", res.References)
	}
}

// The syntax baseline this backend replaces already resolved both of these
// receiver shapes, so losing them would make the override a regression.
func TestReceiverShapesStillResolve(t *testing.T) {
	res := indexFixture(t, map[string]string{"m.py": `class Store:
    def save(self):
        return 1

    def helper(self):
        return self.save()

def run():
    s = Store()
    return s.save()
`})
	if !hasSymbol(res, "Store.save") {
		t.Errorf("methods must be qualified by their class; symbols=%+v", res.Symbols)
	}
	if !hasRef(res, "Store.helper", "Store.save") {
		t.Error("self.save() must resolve to Store.save")
	}
	if !hasRef(res, "run", "Store.save") {
		t.Error("a local built by a constructor must resolve its method calls")
	}
}

// A receiver with no knowable class is left as a bare name rather than guessed at.
func TestUnknowableReceiverStaysBare(t *testing.T) {
	res := indexFixture(t, map[string]string{"m.py": `def run(dep):
    return dep.compute()
`})
	for _, r := range res.References {
		if r.ToSymbol == "compute" {
			return // recorded bare, which the merge drops if nothing matches
		}
	}
	// Not recording it at all is also acceptable; inventing a target is not.
	for _, r := range res.References {
		if r.ToSymbol != "" && r.ToSymbol != "compute" && r.FromSymbol == "run" {
			t.Errorf("invented a target for an unknowable receiver: %+v", r)
		}
	}
}

// Base classes are the closest thing Python has to declared interfaces.
func TestBaseClassesRecorded(t *testing.T) {
	res := indexFixture(t, map[string]string{"m.py": `class Base:
    pass

class Impl(Base):
    pass
`})
	found := false
	for _, im := range res.Implementations {
		if im.TypeName == "Impl" && im.IfaceName == "Base" {
			found = true
		}
	}
	if !found {
		t.Errorf("Impl(Base) should be recorded; impls=%+v", res.Implementations)
	}
}

// A file that does not parse must degrade rather than abort the whole run.
func TestSyntaxErrorDegradesOnly(t *testing.T) {
	res := indexFixture(t, map[string]string{
		"good.py": "def ok():\n    return 1\n",
		"bad.py":  "def broken(:\n",
	})
	if !res.Degraded {
		t.Error("a syntax error should mark the result degraded")
	}
	if !hasSymbol(res, "ok") {
		t.Error("the parsable file must still be indexed")
	}
}
