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
	// Class members live in a container scope, so they stay indexed (bare names —
	// member qualification was trimmed with the rest of deep binding).
	for _, name := range []string{"save", "helper", "handler"} {
		if d, ok := defByName(fs, name); !ok {
			t.Errorf("missing %q", name)
		} else if d.Local {
			t.Errorf("%q should not be local", name)
		}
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
	// Class members stay indexed as bare names; qualification was trimmed.
	for _, name := range []string{"save", "helper", "handler"} {
		if d, ok := defByName(fs, name); !ok {
			t.Errorf("missing %q", name)
		} else if d.Local {
			t.Errorf("%q should not be local", name)
		}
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
	for _, name := range []string{"save", "helper", "handler"} {
		if d, ok := defByName(fs, name); !ok {
			t.Errorf("missing %q", name)
		} else if d.Local {
			t.Errorf("%q should not be local", name)
		}
	}
	// A function body is an execution scope, so its assignment stays local.
	if d, ok := defByName(fs, "local_only"); ok && !d.Local {
		t.Errorf("local_only should be classified local")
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
