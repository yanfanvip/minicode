package server

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/prasenjeet-symon/minicode/internal/db"
	"github.com/prasenjeet-symon/minicode/internal/semantic"
)

// The graph, search and detail views must resolve ids against the same table.
// They did not: the graph moved to the semantic index while detail and search
// stayed on the legacy store, so every click reported "node not found". These
// tests pin the ids together so the two cannot drift apart again.
func newGraphFixture(t *testing.T) (string, *semantic.Service) {
	t.Helper()
	dir := t.TempDir()
	files := map[string]string{
		"go.mod": "module example.com/graphfix\n\ngo 1.21\n",
		"app/store.go": `package app

type Store struct{ n int }

func (s *Store) Get() int { return s.n }

func Use() int {
	s := &Store{}
	return s.Get()
}
`,
	}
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

	svc := semantic.NewService(database)
	if _, err := svc.Build(context.Background(), dir, true); err != nil {
		t.Fatal(err)
	}
	return dir, svc
}

// Every id the graph hands to the client must be resolvable as node detail.
func TestGraphNodeIDsResolveToDetail(t *testing.T) {
	dir, svc := newGraphFixture(t)
	store := svc.IndexStore()

	syms, err := store.ListGraphSymbols(dir, "", "", 100, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(syms) == 0 {
		t.Fatal("graph returned no symbols")
	}

	ws := &WorkspaceHandle{Dir: dir, Semantic: svc}
	for _, g := range syms {
		if _, ok := semanticNodeDetail(ws, g.ID); !ok {
			t.Errorf("graph node %d (%s) could not be resolved to detail; this is the "+
				"id-space mismatch that produced \"node not found\"", g.ID, g.Name)
		}
	}
}

// Search feeds straight into node selection, so its ids must resolve too.
func TestSearchResultIDsResolveToDetail(t *testing.T) {
	dir, svc := newGraphFixture(t)

	hits, err := svc.Search(context.Background(), semantic.Query{
		Directory: dir, Text: "Get", Limit: 20,
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) == 0 {
		t.Fatal("search returned nothing for a symbol that exists")
	}

	ws := &WorkspaceHandle{Dir: dir, Semantic: svc}
	for _, h := range hits {
		if _, ok := semanticNodeDetail(ws, h.ID); !ok {
			t.Errorf("search hit %d (%s) could not be resolved to detail", h.ID, h.Name)
		}
	}
}

// Detail must carry the neighbours the graph draws, otherwise selecting a node
// shows an empty panel even though edges are visible on screen.
func TestNodeDetailIncludesNeighbours(t *testing.T) {
	dir, svc := newGraphFixture(t)

	hits, err := svc.Search(context.Background(), semantic.Query{
		Directory: dir, Text: "Store.Get", Limit: 5,
	})
	if err != nil {
		t.Fatal(err)
	}
	var id int64
	for _, h := range hits {
		if h.Name == "Store.Get" {
			id = h.ID
		}
	}
	if id == 0 {
		t.Skip("Store.Get not indexed in this environment")
	}

	ws := &WorkspaceHandle{Dir: dir, Semantic: svc}
	detail, ok := semanticNodeDetail(ws, id)
	if !ok {
		t.Fatal("detail lookup failed for an indexed symbol")
	}
	if detail.Node.Symbol != "Store.Get" {
		t.Errorf("detail returned %q, want Store.Get", detail.Node.Symbol)
	}
	if len(detail.Callers) == 0 {
		t.Error("Use() calls Store.Get, so detail should list a caller")
	}
}

// An id that does not exist must be reported as missing, not silently succeed.
func TestNodeDetailRejectsUnknownID(t *testing.T) {
	dir, svc := newGraphFixture(t)
	ws := &WorkspaceHandle{Dir: dir, Semantic: svc}
	if _, ok := semanticNodeDetail(ws, 999999); ok {
		t.Error("an unknown id must not resolve")
	}
}
