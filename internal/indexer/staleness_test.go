package indexer

import (
	"context"
	"os"
	"path/filepath"
	"testing"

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
	idx := New(dir, store)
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

	entries2, err := store.GetByDoc(docPath)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries2) != 2 {
		t.Fatalf("expected 2 sections after re-index, got %d", len(entries2))
	}
	for _, e := range entries2 {
		if len(e.Labels) == 0 {
			t.Errorf("section %d has no labels", e.PageNum)
		}
	}
}

// Deleted files should be pruned from the index on the next run.
func TestRun_prunesDeletedFiles(t *testing.T) {
	dir := t.TempDir()
	doc1 := filepath.Join(dir, "a.md")
	doc2 := filepath.Join(dir, "b.md")
	writeDoc(t, doc1, "# A\n\nHello.\n")
	writeDoc(t, doc2, "# B\n\nWorld.\n")

	idx, store := newTestIndexer(t, dir)
	if err := idx.Run(context.Background()); err != nil {
		t.Fatal(err)
	}

	docs, err := store.ListIndexedDocPaths(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(docs) != 2 {
		t.Fatalf("expected 2 docs, got %d", len(docs))
	}

	// Delete one file and re-run.
	os.Remove(doc2)
	if err := idx.Run(context.Background()); err != nil {
		t.Fatal(err)
	}

	docs, err = store.ListIndexedDocPaths(dir)
	if err != nil {
		t.Fatal(err)
	}
	if len(docs) != 1 {
		t.Fatalf("expected 1 doc after deletion, got %d", len(docs))
	}
	if docs[0] != doc1 {
		t.Fatalf("wrong doc remaining: %s", docs[0])
	}
}

// Unchanged files should be skipped on re-run.
func TestRun_skipsUnchangedFiles(t *testing.T) {
	dir := t.TempDir()
	docPath := filepath.Join(dir, "doc.md")
	writeDoc(t, docPath, "# Title\n\nContent.\n")

	idx, store := newTestIndexer(t, dir)
	if err := idx.Run(context.Background()); err != nil {
		t.Fatal(err)
	}

	entries, err := store.GetByDoc(docPath)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Fatalf("expected 1 section, got %d", len(entries))
	}

	// Run again without changing the file — should be a no-op.
	if err := idx.Run(context.Background()); err != nil {
		t.Fatal(err)
	}
	entries2, err := store.GetByDoc(docPath)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries2) != 1 {
		t.Fatalf("expected 1 section (unchanged), got %d", len(entries2))
	}
}
