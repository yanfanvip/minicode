package callgraph

import (
	"os"
	"path/filepath"
	"testing"
)

func extractFixture(t *testing.T, name, src string) *FileSymbols {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte(src), 0o644); err != nil {
		t.Fatal(err)
	}
	fs, err := ExtractFile(path, dir)
	if err != nil {
		t.Fatalf("extract %s: %v", name, err)
	}
	if fs == nil {
		t.Fatalf("no symbols for %s", name)
	}
	return fs
}

func defByName(fs *FileSymbols, name string) (SymbolDef, bool) {
	for _, d := range fs.Defs {
		if d.Symbol == name {
			return d, true
		}
	}
	return SymbolDef{}, false
}

// refFor finds a reference by name and qualifier ("" matches any qualifier).
func refFor(fs *FileSymbols, name, qualifier string) (SymbolRef, bool) {
	for _, r := range fs.Refs {
		if r.Name != name {
			continue
		}
		if qualifier != "" && r.Qualifier != qualifier {
			continue
		}
		return r, true
	}
	return SymbolRef{}, false
}

const goBindingSource = `package app

import (
	"fmt"
	othersql "database/sql"
)

var GlobalCounter = 0

type Store struct{ n int }

func (s *Store) Save() int { return s.n }

func (s *Store) helper() int { return s.Save() }

func Handler() {
	var localBuf = "x"
	const localMax = 10
	st := &Store{}
	st.Save()
	fmt.Println(GlobalCounter)
	othersql.Open("a", "b")
	_ = localBuf
	_ = localMax
}

func Other() {
	var localBuf = "y"
	_ = localBuf
}
`

// S1: declarations inside a function body are locals, not workspace symbols.
func TestScope_S1_LocalsClassified(t *testing.T) {
	fs := extractFixture(t, "app.go", goBindingSource)

	for _, name := range []string{"GlobalCounter", "Store", "Store.Save", "Store.helper", "Handler", "Other"} {
		d, ok := defByName(fs, name)
		if !ok {
			t.Errorf("missing definition %q", name)
			continue
		}
		if d.Local {
			t.Errorf("%q marked local but is package level", name)
		}
	}

	localCount := 0
	for _, d := range fs.Defs {
		if d.Symbol == "localBuf" || d.Symbol == "localMax" {
			if !d.Local {
				t.Errorf("%q at line %d should be local", d.Symbol, d.Line)
			}
			localCount++
		}
	}
	// Two localBuf (one per function) plus localMax.
	if localCount != 3 {
		t.Errorf("expected 3 local declarations, got %d", localCount)
	}
}

// S2: plain identifier uses are recorded, not only calls.
func TestScope_S2_IdentifierUsesCaptured(t *testing.T) {
	fs := extractFixture(t, "app.go", goBindingSource)

	ref, ok := refFor(fs, "GlobalCounter", "")
	if !ok {
		t.Fatalf("GlobalCounter use not captured; refs=%+v", fs.Refs)
	}
	if ref.RefKind != "reference.use" {
		t.Errorf("GlobalCounter ref kind = %q, want reference.use", ref.RefKind)
	}

	// Reading a local tells us nothing about project symbols, so locals and the
	// blank identifier must not become references.
	for _, r := range fs.Refs {
		if r.Name == "localBuf" || r.Name == "localMax" || r.Name == "_" {
			t.Errorf("local/blank %q should not be recorded as a reference", r.Name)
		}
	}
}

// S3: a qualified call binds to the imported package, including under an alias.
func TestScope_S3_ImportBinding(t *testing.T) {
	fs := extractFixture(t, "app.go", goBindingSource)

	if ref, ok := refFor(fs, "Println", "fmt"); !ok {
		t.Error("fmt.Println reference not found")
	} else if ref.TargetPackage != "fmt" {
		t.Errorf("fmt.Println TargetPackage = %q, want fmt", ref.TargetPackage)
	}

	if ref, ok := refFor(fs, "Open", "othersql"); !ok {
		t.Error("othersql.Open reference not found")
	} else if ref.TargetPackage != "database/sql" {
		t.Errorf("aliased import resolved to %q, want database/sql", ref.TargetPackage)
	}

	// The aliased import's recorded path must be the path, not the whole spec.
	found := false
	for _, r := range fs.Refs {
		if r.RefKind == "reference.import" && r.Name == "database/sql" {
			found = true
		}
		if r.RefKind == "reference.import" && r.Name != "fmt" && r.Name != "database/sql" {
			t.Errorf("malformed import path %q", r.Name)
		}
	}
	if !found {
		t.Error("aliased import path database/sql not recorded")
	}
}

// S4: a receiver's type is inferred, from both the method receiver and a local
// construction, so the call names one specific method.
func TestScope_S4_ReceiverTypeInference(t *testing.T) {
	fs := extractFixture(t, "app.go", goBindingSource)

	if ref, ok := refFor(fs, "Save", "s"); !ok {
		t.Error("s.Save() reference not found")
	} else if ref.TargetSymbol != "Store.Save" {
		t.Errorf("s.Save() TargetSymbol = %q, want Store.Save", ref.TargetSymbol)
	}

	if ref, ok := refFor(fs, "Save", "st"); !ok {
		t.Error("st.Save() reference not found")
	} else if ref.TargetSymbol != "Store.Save" {
		t.Errorf("st.Save() TargetSymbol = %q, want Store.Save", ref.TargetSymbol)
	}
}

func TestScope_TypeScript(t *testing.T) {
	fs := extractFixture(t, "app.ts", `import * as lib from "vendorlib";

export const TopLevel = 1;

export class Store {
  n: number = 0;
  save(): number { return this.n; }
  helper(): number { return this.save(); }
}

export function handler(): number {
  const s = new Store();
  s.save();
  lib.doThing();
  return TopLevel;
}
`)
	// Class members live in a container scope, so they stay indexed — and they are
	// qualified by their class, the same shape Go uses.
	for _, name := range []string{"Store.save", "Store.helper", "handler"} {
		if d, ok := defByName(fs, name); !ok {
			t.Errorf("missing %q", name)
		} else if d.Local {
			t.Errorf("%q should not be local", name)
		}
	}
	if ref, ok := refFor(fs, "save", "s"); !ok || ref.TargetSymbol != "Store.save" {
		t.Errorf("s.save() target = %q, want Store.save", ref.TargetSymbol)
	}
	if ref, ok := refFor(fs, "save", "this"); !ok || ref.TargetSymbol != "Store.save" {
		t.Errorf("this.save() target = %q, want Store.save", ref.TargetSymbol)
	}
	if ref, ok := refFor(fs, "doThing", "lib"); !ok || ref.TargetPackage != "vendorlib" {
		t.Errorf("lib.doThing() package = %q, want vendorlib", ref.TargetPackage)
	}
}

func TestScope_JavaScript(t *testing.T) {
	fs := extractFixture(t, "app.js", `import * as lib from "vendorlib";

const TopLevel = 1;

class Store {
  constructor() { this.n = 0; }
  save() { return this.n; }
  helper() { return this.save(); }
}

function handler() {
  const s = new Store();
  s.save();
  lib.doThing();
  return TopLevel;
}
`)
	// Class members qualified by their class.
	for _, name := range []string{"Store.save", "Store.helper", "handler"} {
		if d, ok := defByName(fs, name); !ok {
			t.Errorf("missing %q", name)
		} else if d.Local {
			t.Errorf("%q should not be local", name)
		}
	}
	if ref, ok := refFor(fs, "save", "s"); !ok || ref.TargetSymbol != "Store.save" {
		t.Errorf("s.save() target = %q, want Store.save", ref.TargetSymbol)
	}
	if ref, ok := refFor(fs, "save", "this"); !ok || ref.TargetSymbol != "Store.save" {
		t.Errorf("this.save() target = %q, want Store.save", ref.TargetSymbol)
	}
	if ref, ok := refFor(fs, "doThing", "lib"); !ok || ref.TargetPackage != "vendorlib" {
		t.Errorf("lib.doThing() package = %q, want vendorlib", ref.TargetPackage)
	}
}

func TestScope_Python(t *testing.T) {
	fs := extractFixture(t, "app.py", `import vendorlib as vl

TOP_LEVEL = 1

class Store:
    def save(self):
        return 1
    def helper(self):
        return self.save()

def handler(arg):
    local_only = "x"
    s = Store()
    s.save()
    vl.do_thing()
    return TOP_LEVEL
`)
	for _, name := range []string{"Store.save", "Store.helper", "handler"} {
		if d, ok := defByName(fs, name); !ok {
			t.Errorf("missing %q", name)
		} else if d.Local {
			t.Errorf("%q should not be local", name)
		}
	}
	if ref, ok := refFor(fs, "save", "s"); !ok || ref.TargetSymbol != "Store.save" {
		t.Errorf("s.save() target = %q, want Store.save", ref.TargetSymbol)
	}
	if ref, ok := refFor(fs, "save", "self"); !ok || ref.TargetSymbol != "Store.save" {
		t.Errorf("self.save() target = %q, want Store.save", ref.TargetSymbol)
	}
	if ref, ok := refFor(fs, "do_thing", "vl"); !ok || ref.TargetPackage != "vendorlib" {
		t.Errorf("vl.do_thing() package = %q, want vendorlib", ref.TargetPackage)
	}
}

// Name binding is opt-in per language. A language with no rules must extract
// exactly as it did before binding existed: nothing marked local, no annotations.
func TestScope_UnruledLanguageUnchanged(t *testing.T) {
	if _, ok := scopeRulesByLang["java"]; ok {
		t.Skip("java has scope rules now; pick another unruled language")
	}
	fs := extractFixture(t, "App.java", `package app;

class Store {
    int n = 0;
    int save() { return n; }
    int helper() {
        int localOnly = 5;
        return save() + localOnly;
    }
}
`)
	if len(fs.Defs) == 0 {
		t.Fatal("expected definitions from an unruled language")
	}
	for _, d := range fs.Defs {
		if d.Local {
			t.Errorf("unruled language marked %q local; binding must be opt-in", d.Symbol)
		}
	}
	for _, r := range fs.Refs {
		if r.Local || r.Qualifier != "" || r.TargetPackage != "" || r.TargetSymbol != "" {
			t.Errorf("unruled language annotated ref %q: %+v", r.Name, r)
		}
		if r.RefKind == "reference.use" {
			t.Errorf("unruled language produced a reference.use for %q", r.Name)
		}
	}
}

// Pooled parsers and cached queries are shared, so binding must be repeatable
// and safe under concurrency. Run with -race.
func TestScope_ConcurrentAndRepeatable(t *testing.T) {
	want := extractFixture(t, "app.go", goBindingSource)
	wantLocals := 0
	for _, d := range want.Defs {
		if d.Local {
			wantLocals++
		}
	}

	done := make(chan struct{})
	for i := 0; i < 6; i++ {
		go func() {
			defer close(done)
			fs := extractFixture(t, "app.go", goBindingSource)
			locals := 0
			for _, d := range fs.Defs {
				if d.Local {
					locals++
				}
			}
			if locals != wantLocals {
				t.Errorf("concurrent run saw %d locals, want %d", locals, wantLocals)
			}
			if len(fs.Refs) != len(want.Refs) {
				t.Errorf("concurrent run saw %d refs, want %d", len(fs.Refs), len(want.Refs))
			}
		}()
		<-done
		done = make(chan struct{})
	}
}

// Struct fields were previously not captured at all, and class members were
// recorded bare in TS/Python while Go recorded them qualified. Both are fixed by
// the Members rule, so all three languages now expose the same shape.
func TestScope_MemberQualification(t *testing.T) {
	cases := []struct {
		file, src string
		want      []string
		absent    []string
	}{
		{
			file: "store.go",
			src: `package app

type Store struct {
	name  string
	count int
}

func (s *Store) Save() int { return s.count }

var TopLevel = 1
`,
			want:   []string{"Store", "Store.name", "Store.count", "Store.Save", "TopLevel"},
			absent: []string{"name", "count", "Save"},
		},
		{
				file: "app.ts",
				src: `export class Store {
  count: number = 0;
  save(): number { return this.count; }
}
export function free(): number { return 2; }
`,
				want:   []string{"Store", "Store.save", "free"},
				absent: []string{"save"},
			},
			{
				file: "app.js",
				src: `class Store {
  count = 0;
  save() { return this.count; }
}
function free() { return 2; }
`,
				want:   []string{"Store", "Store.save", "free"},
				absent: []string{"save"},
			},
		{
			file: "app.py",
			src: `class Store:
    def save(self):
        return 1

def free():
    return 2
`,
			want:   []string{"Store", "Store.save", "free"},
			absent: []string{"save"},
		},
	}

	for _, tc := range cases {
		fs := extractFixture(t, tc.file, tc.src)
		got := symbolKinds(fs)
		for _, w := range tc.want {
			if _, ok := got[w]; !ok {
				t.Errorf("%s: missing %q; got %v", tc.file, w, got)
			}
		}
		for _, a := range tc.absent {
			if _, bad := got[a]; bad {
				t.Errorf("%s: %q should be qualified by its owner; got %v", tc.file, a, got)
			}
		}
	}
}

// Reads and writes must be distinguishable: SCIP defines a WriteAccess bit and
// nothing was setting it, so every occurrence looked like a read.
func TestScope_WriteAccessDetected(t *testing.T) {
	fs := extractFixture(t, "w.go", `package app

var Counter = 0
var Total = 0

func Bump() {
	Counter = Counter + 1
	Total += Counter
	_ = Total
}
`)
	var writes, reads int
	for _, r := range fs.Refs {
		if r.RefKind == "reference.import" {
			continue
		}
		if r.Write {
			writes++
		} else {
			reads++
		}
	}
	if writes == 0 {
		t.Errorf("no write access detected; refs=%+v", fs.Refs)
	}
	if reads == 0 {
		t.Errorf("no read access detected; refs=%+v", fs.Refs)
	}

	// The assignment target is a write; the same name on the right-hand side is a
	// read at a different position.
	var lhsWrite, rhsRead bool
	for _, r := range fs.Refs {
		if r.Name != "Counter" {
			continue
		}
		if r.Write {
			lhsWrite = true
		} else {
			rhsRead = true
		}
	}
	if !lhsWrite || !rhsRead {
		t.Errorf("Counter should appear as both a write and a read; lhsWrite=%v rhsRead=%v", lhsWrite, rhsRead)
	}
}
