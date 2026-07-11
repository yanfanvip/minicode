package callgraph

import (
	"path/filepath"
	"testing"

	"github.com/prasenjeet-symon/minicode/internal/db"
)

func setupTestStore(t *testing.T) *Store {
	t.Helper()
	database, err := db.Open(filepath.Join(t.TempDir(), "callgraph.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close() })
	return NewStore(database)
}

func seedNode(t *testing.T, store *Store, dir, symbol string) CallNode {
	t.Helper()
	node, err := store.UpsertNode(CallNode{
		Directory: dir,
		Package:   "pkg",
		Symbol:    symbol,
		FilePath:  symbol + ".go",
		Line:      1,
		Kind:      KindFunction,
	})
	if err != nil {
		t.Fatal(err)
	}
	return *node
}

func seedEdge(t *testing.T, store *Store, dir string, callerID, calleeID int64) {
	t.Helper()
	if _, err := store.AddEdge(CallEdge{
		Directory: dir,
		CallerID:  callerID,
		CalleeID:  calleeID,
		CallType:  CallDirect,
	}); err != nil {
		t.Fatal(err)
	}
}

func TestListKeyNodesByDirectoryRanksByDegree(t *testing.T) {
	store := setupTestStore(t)
	dir := t.TempDir()
	a := seedNode(t, store, dir, "A")
	b := seedNode(t, store, dir, "B")
	c := seedNode(t, store, dir, "C")
	d := seedNode(t, store, dir, "D")
	e := seedNode(t, store, dir, "E")

	seedEdge(t, store, dir, a.ID, b.ID)
	seedEdge(t, store, dir, a.ID, c.ID)
	seedEdge(t, store, dir, a.ID, d.ID)
	seedEdge(t, store, dir, b.ID, c.ID)
	seedEdge(t, store, dir, e.ID, a.ID)

	nodes, err := store.ListKeyNodesByDirectory(dir, "", "", 3)
	if err != nil {
		t.Fatal(err)
	}

	got := []string{}
	for _, node := range nodes {
		got = append(got, node.Symbol)
	}
	want := []string{"A", "B", "C"}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("nodes = %v, want %v", got, want)
		}
	}
}

func TestListEdgesByDirectoryForKeyNodesReturnsInducedEdges(t *testing.T) {
	store := setupTestStore(t)
	dir := t.TempDir()
	a := seedNode(t, store, dir, "A")
	b := seedNode(t, store, dir, "B")
	c := seedNode(t, store, dir, "C")
	d := seedNode(t, store, dir, "D")

	seedEdge(t, store, dir, a.ID, b.ID)
	seedEdge(t, store, dir, b.ID, c.ID)
	seedEdge(t, store, dir, a.ID, d.ID)
	seedEdge(t, store, dir, d.ID, c.ID)

	edges, err := store.ListEdgesByDirectoryForKeyNodes(dir, 3)
	if err != nil {
		t.Fatal(err)
	}

	for _, edge := range edges {
		if edge.CallerID == d.ID || edge.CalleeID == d.ID {
			t.Fatalf("edge %+v should not include node D outside top 3 key nodes", edge)
		}
	}
	if len(edges) != 2 {
		t.Fatalf("edge count = %d, want 2", len(edges))
	}
}
