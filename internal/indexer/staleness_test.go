package indexer

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/prasenjeet-symon/minicode/internal/agent"
	"github.com/prasenjeet-symon/minicode/internal/db"
	"github.com/prasenjeet-symon/minicode/internal/docindex"
)

func newTestIndexer(t *testing.T, dir string) (*Indexer, *docindex.Store) {
	t.Helper()
	database, err := db.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close() })

	store := docindex.NewStore(database)
	idx := New(dir, store, &agent.LoopRunner{}).WithAutoOnly(true)
	return idx, store
}

func writeDoc(t *testing.T, path, body string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

// An edit that keeps the heading count identical must still be re-indexed:
// comparing section counts could not see it, comparing content can.
func TestRun_reindexesEditedDocWithSameSectionCount(t *testing.T) {
	dir := t.TempDir()
	docPath := filepath.Join(dir, "guide.md")
	writeDoc(t, docPath, "# Alpha\n\nOriginal body.\n\n# Beta\n\nMore.\n")

	idx, store := newTestIndexer(t, dir)
	if err := idx.Run(context.Background()); err != nil {
		t.Fatal(err)
	}

	entries, err := store.GetByDoc(docPath)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 {
		t.Fatalf("expected 2 sections indexed, got %d", len(entries))
	}
	firstHash, ok, err := store.DocContentHash(docPath)
	if err != nil || !ok {
		t.Fatalf("hash not recorded: ok=%v err=%v", ok, err)
	}

	// Same number of headings, different titles and body.
	writeDoc(t, docPath, "# Gamma\n\nRewritten body.\n\n# Delta\n\nMore.\n")
	if err := idx.Run(context.Background()); err != nil {
		t.Fatal(err)
	}

	secondHash, _, err := store.DocContentHash(docPath)
	if err != nil {
		t.Fatal(err)
	}
	if secondHash == firstHash {
		t.Fatal("content hash unchanged after edit")
	}
	entries, err = store.GetByDoc(docPath)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 {
		t.Fatalf("expected 2 sections after re-index, got %d", len(entries))
	}
	if entries[0].SectionTitle != "Gamma" {
		t.Errorf("stale section title %q, want Gamma", entries[0].SectionTitle)
	}
}

func TestRun_skipsUnchangedDoc(t *testing.T) {
	dir := t.TempDir()
	docPath := filepath.Join(dir, "guide.md")
	writeDoc(t, docPath, "# Alpha\n\nBody.\n")

	idx, store := newTestIndexer(t, dir)
	if err := idx.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	before, err := store.GetByDoc(docPath)
	if err != nil || len(before) == 0 {
		t.Fatalf("first run indexed nothing: %v", err)
	}
	firstIndexedAt := before[0].IndexedAt

	if err := idx.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	after, err := store.GetByDoc(docPath)
	if err != nil {
		t.Fatal(err)
	}
	if after[0].IndexedAt != firstIndexedAt {
		t.Error("unchanged document was re-indexed")
	}
}

// A removed source file must not keep answering project_context/doc_tree and doc_retrieve.
func TestRun_prunesDeletedDocs(t *testing.T) {
	dir := t.TempDir()
	keep := filepath.Join(dir, "keep.md")
	gone := filepath.Join(dir, "gone.md")
	writeDoc(t, keep, "# Keep\n\nBody.\n")
	writeDoc(t, gone, "# Gone\n\nBody.\n")

	idx, store := newTestIndexer(t, dir)
	if err := idx.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	paths, err := store.ListIndexedDocPaths(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(paths) != 2 {
		t.Fatalf("expected 2 indexed docs, got %d", len(paths))
	}

	if err := os.Remove(gone); err != nil {
		t.Fatal(err)
	}
	if err := idx.Run(context.Background()); err != nil {
		t.Fatal(err)
	}

	paths, err = store.ListIndexedDocPaths(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(paths) != 1 || paths[0] != keep {
		t.Fatalf("expected only %s to remain, got %v", keep, paths)
	}
}

// "every document was deleted" must still prune, not bail out early.
func TestRun_prunesWhenAllDocsDeleted(t *testing.T) {
	dir := t.TempDir()
	docPath := filepath.Join(dir, "only.md")
	writeDoc(t, docPath, "# Only\n\nBody.\n")

	idx, store := newTestIndexer(t, dir)
	if err := idx.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(docPath); err != nil {
		t.Fatal(err)
	}
	if err := idx.Run(context.Background()); err != nil {
		t.Fatal(err)
	}

	paths, err := store.ListIndexedDocPaths(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(paths) != 0 {
		t.Fatalf("expected an empty index, got %v", paths)
	}
}

// autoOnly must not leave label-less skeleton rows behind: those rows would
// count as "indexed" and permanently mask the document from the manual build.
func TestRun_autoOnlyLeavesNoUnlabeledRows(t *testing.T) {
	dir := t.TempDir()
	// No headings at all, so the rules path cannot label it.
	plain := filepath.Join(dir, "notes.txt")
	writeDoc(t, plain, "just a flat paragraph with no structure at all\n")

	idx, store := newTestIndexer(t, dir)
	if err := idx.Run(context.Background()); err != nil {
		t.Fatal(err)
	}

	entries, err := store.GetByDoc(plain)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("expected no rows for the skipped document, got %d", len(entries))
	}
}
