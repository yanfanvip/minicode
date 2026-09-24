package docindex

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/prasenjeet-symon/minicode/internal/db"
)

func newTestStore(t *testing.T) *Store {
	t.Helper()
	database, err := db.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close() })
	return NewStore(database)
}

func seed(t *testing.T, s *Store, docPath string) {
	t.Helper()
	if err := s.Upsert(&PageEntry{
		DocPath:     docPath,
		PageNum:     1,
		Labels:      []string{"label"},
		ContentHash: "hash-" + docPath,
	}); err != nil {
		t.Fatal(err)
	}
}

// "_" is a single-character wildcard in LIKE, and directory names are full of
// them, so an unescaped prefix would reach into sibling directories.
func TestPrefixQueriesDoNotTreatUnderscoreAsWildcard(t *testing.T) {
	s := newTestStore(t)
	seed(t, s, "/repo/my_docs/a.md")
	seed(t, s, "/repo/myXdocs/b.md")

	paths, err := s.ListIndexedDocPaths("/repo/my_docs")
	if err != nil {
		t.Fatal(err)
	}
	if len(paths) != 1 || paths[0] != "/repo/my_docs/a.md" {
		t.Fatalf("prefix matched too much: %v", paths)
	}
}

func TestPrefixQueriesMatchWindowsPaths(t *testing.T) {
	s := newTestStore(t)
	seed(t, s, `E:\work\docs\a.md`)
	seed(t, s, `E:\other\b.md`)

	entries, err := s.ListDocFiles(`E:\work`)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].DocPath != `E:\work\docs\a.md` {
		t.Fatalf("windows prefix match wrong: %+v", entries)
	}
}

func TestSemanticSearchWithVectorUsesPrecomputedQuery(t *testing.T) {
	s := newTestStore(t)
	seed(t, s, "/repo/a.md")

	// Upsert 没有写入 embedding，因此结果只证明向量入口可正常运行，且不触发嵌入。
	hits, err := s.SemanticSearchWithVector(context.Background(), "/repo", []float32{1, 0}, 5)
	if err != nil {
		t.Fatal(err)
	}
	if len(hits) != 0 {
		t.Fatalf("expected no hits without indexed embeddings, got %d", len(hits))
	}
}

func TestEmptyPrefixMatchesEverything(t *testing.T) {
	s := newTestStore(t)
	seed(t, s, "/repo/a.md")
	seed(t, s, "/elsewhere/b.md")

	docs, err := s.ListDocsEnriched("")
	if err != nil {
		t.Fatal(err)
	}
	if len(docs) != 2 {
		t.Fatalf("expected 2 docs, got %d", len(docs))
	}
}

func TestDeleteAllByPrefixIsScoped(t *testing.T) {
	s := newTestStore(t)
	seed(t, s, "/repo/my_docs/a.md")
	seed(t, s, "/repo/myXdocs/b.md")

	if err := s.DeleteAllByPrefix("/repo/my_docs"); err != nil {
		t.Fatal(err)
	}
	paths, err := s.ListIndexedDocPaths("")
	if err != nil {
		t.Fatal(err)
	}
	if len(paths) != 1 || paths[0] != "/repo/myXdocs/b.md" {
		t.Fatalf("delete hit the wrong rows: %v", paths)
	}
}

func TestDocContentHashRoundTrip(t *testing.T) {
	s := newTestStore(t)
	if _, ok, err := s.DocContentHash("/nope.md"); err != nil || ok {
		t.Fatalf("expected miss, got ok=%v err=%v", ok, err)
	}

	if err := s.EnsureSectionMeta("/repo/a.md", 1, "Title", 1, "abc123", 1000, 42); err != nil {
		t.Fatal(err)
	}
	hash, ok, err := s.DocContentHash("/repo/a.md")
	if err != nil || !ok || hash != "abc123" {
		t.Fatalf("hash = %q ok=%v err=%v", hash, ok, err)
	}
	if _, mtime, size, indexed, err := s.DocFileState("/repo/a.md"); err != nil || !indexed || mtime != 1000 || size != 42 {
		t.Fatalf("file state = mtime=%d size=%d indexed=%v err=%v", mtime, size, indexed, err)
	}

	// A label-only upsert (what submit_doc_index does) must not erase the hash.
	if err := s.Upsert(&PageEntry{DocPath: "/repo/a.md", PageNum: 1, Labels: []string{"x"}}); err != nil {
		t.Fatal(err)
	}
	hash, _, err = s.DocContentHash("/repo/a.md")
	if err != nil {
		t.Fatal(err)
	}
	if hash != "abc123" {
		t.Fatalf("hash clobbered by label upsert: %q", hash)
	}
}
