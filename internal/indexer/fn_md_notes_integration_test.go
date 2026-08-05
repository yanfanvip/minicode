package indexer

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/prasenjeet-symon/minicode/internal/db"
	"github.com/prasenjeet-symon/minicode/internal/docindex"
	"github.com/prasenjeet-symon/minicode/internal/note"
)

func TestFnMDNoteSyncIntegration(t *testing.T) {
	src := filepath.Join("..", "..", "fn.md")
	raw, err := os.ReadFile(src)
	if err != nil {
		t.Skip("fn.md not present:", err)
	}

	tmpDir := t.TempDir()
	docPath := filepath.Join(tmpDir, "fn.md")
	if err := os.WriteFile(docPath, raw, 0o644); err != nil {
		t.Fatal(err)
	}

	database, err := db.Open(filepath.Join(tmpDir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close() })

	noteStore := note.NewStore(database)
	docStore := docindex.NewStore(database)

	pages, err := ExtractTextFile(docPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("extracted sections: %d", len(pages))
	if len(pages) < 100 {
		t.Fatalf("expected 100+ sections, got %d", len(pages))
	}

	for _, p := range pages {
		if err := docStore.EnsureSectionMeta(docPath, p.PageNum, p.SectionTitle, p.HeadingLevel, "test-hash"); err != nil {
			t.Fatal(err)
		}
		labels := AutoSectionLabels(p, PageCorpus{PageNum: p.PageNum, Keywords: extractKeywords(p.Text)}, "fn.md")
		if err := docStore.Upsert(&docindex.PageEntry{
			DocPath:      docPath,
			PageNum:      p.PageNum,
			SectionTitle: p.SectionTitle,
			HeadingLevel: p.HeadingLevel,
			Labels:       labels,
		}); err != nil {
			t.Fatal(err)
		}
	}

	opts := docindex.FinalizeOptions{
		WorkspaceDir: tmpDir,
		NoteStore:    noteStore,
		ListSections: func(path string) ([]docindex.SectionSource, error) {
			ps, err := ExtractTextFile(path)
			if err != nil {
				return nil, err
			}
			out := make([]docindex.SectionSource, len(ps))
			for i, p := range ps {
				out[i] = docindex.SectionSource{
					PageNum: p.PageNum, SectionTitle: p.SectionTitle, HeadingLevel: p.HeadingLevel, Text: p.Text,
				}
			}
			return out, nil
		},
		SectionText: func(path string, pageNum int) (string, error) {
			ps, err := ExtractTextFile(path)
			if err != nil {
				return "", err
			}
			if pt, ok := PageTextByNumber(ps, pageNum); ok {
				return pt.Text, nil
			}
			return "", err
		},
	}
	if err := docindex.FinalizeDocument(context.Background(), docStore, opts, docPath); err != nil {
		t.Fatal(err)
	}

	notes, err := noteStore.List(tmpDir)
	if err != nil {
		t.Fatal(err)
	}
	t.Logf("notes synced: %d", len(notes))
	if len(notes) < 100 {
		t.Fatalf("expected 100+ notes, got %d", len(notes))
	}

	var createApp, addPage *note.Note
	for _, n := range notes {
		if n.Title == "创建应用" {
			createApp = n
		}
		if n.Title == "2. 添加静态页面" {
			addPage = n
		}
	}
	if createApp == nil {
		t.Fatal("missing parent note 创建应用")
	}
	if addPage == nil {
		t.Fatal("missing leaf note 2. 添加静态页面")
	}
	if !strings.Contains(createApp.Content, "子章节") || !strings.Contains(createApp.Content, ".minicode/notes/") {
		t.Fatalf("parent note missing child links: %s", truncate(createApp.Content, 400))
	}
	if !strings.Contains(addPage.Content, "index.html") || !strings.Contains(addPage.Content, "Hello fnOS") {
		t.Fatalf("leaf note missing full section body: %s", truncate(addPage.Content, 400))
	}
	if strings.Contains(createApp.Content, "Hello fnOS 应用正在运行") {
		t.Fatal("parent note should not embed full child HTML body")
	}
}

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}
