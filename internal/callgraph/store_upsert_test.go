package callgraph

import "testing"

func node(dir, symbol string, line int) CallNode {
	return CallNode{
		Directory: dir,
		Package:   "pkg",
		Symbol:    symbol,
		FilePath:  symbol + ".go",
		Line:      line,
		Kind:      KindFunction,
	}
}

// Re-upserting a symbol must return the row it already has. LastInsertId reported
// the last *inserted* rowid, so on a rebuild an existing symbol came back with some
// other node's id and inherited its edges.
func TestUpsertNode_ConflictReturnsExistingID(t *testing.T) {
	store := setupTestStore(t)
	dir := t.TempDir()

	first, err := store.UpsertNode(node(dir, "Alpha", 1))
	if err != nil {
		t.Fatal(err)
	}
	// A second, distinct symbol moves the "last inserted rowid" away from Alpha.
	if _, err := store.UpsertNode(node(dir, "Beta", 2)); err != nil {
		t.Fatal(err)
	}

	again, err := store.UpsertNode(node(dir, "Alpha", 42))
	if err != nil {
		t.Fatal(err)
	}
	if again.ID != first.ID {
		t.Fatalf("re-upsert gave id %d, want the existing %d", again.ID, first.ID)
	}
	stored, err := store.GetNode(first.ID)
	if err != nil {
		t.Fatal(err)
	}
	if stored.Line != 42 {
		t.Fatalf("line = %d, want the updated 42", stored.Line)
	}
}

func TestUpsertNodesBatch_IDsAreParallelToInput(t *testing.T) {
	store := setupTestStore(t)
	dir := t.TempDir()

	existing, err := store.UpsertNode(node(dir, "Beta", 1))
	if err != nil {
		t.Fatal(err)
	}

	in := []CallNode{node(dir, "Alpha", 10), node(dir, "Beta", 20), node(dir, "Gamma", 30)}
	ids, err := store.UpsertNodesBatch(in)
	if err != nil {
		t.Fatal(err)
	}
	if len(ids) != len(in) {
		t.Fatalf("got %d ids for %d nodes", len(ids), len(in))
	}
	if ids[1] != existing.ID {
		t.Fatalf("Beta got id %d, want the existing %d", ids[1], existing.ID)
	}
	for i, id := range ids {
		got, err := store.GetNode(id)
		if err != nil {
			t.Fatalf("node %d: %v", i, err)
		}
		if got.Symbol != in[i].Symbol {
			t.Fatalf("ids[%d] points at %q, want %q", i, got.Symbol, in[i].Symbol)
		}
		if got.Line != in[i].Line {
			t.Fatalf("%s line = %d, want %d", got.Symbol, got.Line, in[i].Line)
		}
	}
}

func TestUpsertNodesBatch_Empty(t *testing.T) {
	store := setupTestStore(t)
	ids, err := store.UpsertNodesBatch(nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(ids) != 0 {
		t.Fatalf("got %d ids, want none", len(ids))
	}
}
