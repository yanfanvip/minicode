package callgraph

import (
	"os"
	"path/filepath"
	"sync"
	"testing"
)

func extractSource(t *testing.T, name, src string) *FileSymbols {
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
		t.Fatalf("expected file symbols for %s", name)
	}
	return fs
}

func symbolKinds(fs *FileSymbols) map[string]NodeKind {
	out := make(map[string]NodeKind, len(fs.Defs))
	for _, d := range fs.Defs {
		out[d.Symbol] = d.Kind
	}
	return out
}

const goReceiverSource = `package store

type Store struct{ n int }

func (s *Store) Upsert(v int) int { return s.helper(v) }

func (s Store) Value() int { return s.n }

func helper(v int) int { return v }

func (s *Store) helper(v int) int { return helper(v) }
`

// Method definitions must stay qualified by their receiver type. The receiver
// comes from a second query over the same tree, so this guards the single-parse
// extraction path in extractGoFile.
func TestExtractFile_GoMethodReceivers(t *testing.T) {
	fs := extractSource(t, "store.go", goReceiverSource)
	got := symbolKinds(fs)

	for _, want := range []string{"Store.Upsert", "Store.Value", "Store.helper"} {
		if kind, ok := got[want]; !ok {
			t.Errorf("missing method %q; got %v", want, got)
		} else if kind != KindMethod {
			t.Errorf("method %q has kind %q, want %q", want, kind, KindMethod)
		}
	}
	if kind, ok := got["helper"]; !ok {
		t.Errorf("missing plain function helper; got %v", got)
	} else if kind != KindFunction {
		t.Errorf("helper has kind %q, want %q", kind, KindFunction)
	}
	if _, ok := got["Upsert"]; ok {
		t.Errorf("method Upsert should be qualified as Store.Upsert; got %v", got)
	}
	if kind := got["Store"]; kind != KindType {
		t.Errorf("Store has kind %q, want %q", kind, KindType)
	}
}

// Extraction must be repeatable: taggers and parsers are pooled and reused, so
// leftover state from a previous file would show up as differing output here.
func TestExtractFile_GoRepeatableAcrossReuse(t *testing.T) {
	first := symbolKinds(extractSource(t, "store.go", goReceiverSource))
	for i := 0; i < 3; i++ {
		got := symbolKinds(extractSource(t, "store.go", goReceiverSource))
		if len(got) != len(first) {
			t.Fatalf("run %d produced %d symbols, first run produced %d", i, len(got), len(first))
		}
		for sym, kind := range first {
			if got[sym] != kind {
				t.Fatalf("run %d: symbol %q kind %q, want %q", i, sym, got[sym], kind)
			}
		}
	}
}

// Pooled taggers and parsers are handed to one goroutine at a time; concurrent
// extraction must not interleave state. Run with -race to make this meaningful.
func TestExtractFile_GoConcurrentExtraction(t *testing.T) {
	want := symbolKinds(extractSource(t, "store.go", goReceiverSource))

	var wg sync.WaitGroup
	results := make([]map[string]NodeKind, 8)
	for i := range results {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			results[idx] = symbolKinds(extractSource(t, "store.go", goReceiverSource))
		}(i)
	}
	wg.Wait()

	for i, got := range results {
		if len(got) != len(want) {
			t.Fatalf("goroutine %d produced %d symbols, want %d", i, len(got), len(want))
		}
		for sym, kind := range want {
			if got[sym] != kind {
				t.Fatalf("goroutine %d: symbol %q kind %q, want %q", i, sym, got[sym], kind)
			}
		}
	}
}

// Rust impl methods are qualified from a second query over the shared tree.
func TestExtractFile_RustImplMethods(t *testing.T) {
	fs := extractSource(t, "lib.rs", `
struct Widget { n: i32 }

impl Widget {
    fn build(n: i32) -> Widget { Widget { n } }
    fn value(&self) -> i32 { self.n }
}

fn free_fn() -> i32 { 1 }
`)
	got := symbolKinds(fs)
	for _, want := range []string{"Widget.build", "Widget.value"} {
		if kind, ok := got[want]; !ok {
			t.Errorf("missing impl method %q; got %v", want, got)
		} else if kind != KindMethod {
			t.Errorf("impl method %q has kind %q, want %q", want, kind, KindMethod)
		}
	}
	if _, ok := got["free_fn"]; !ok {
		t.Errorf("missing free_fn; got %v", got)
	}
}
