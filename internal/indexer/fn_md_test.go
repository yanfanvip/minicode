package indexer

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/prasenjeet-symon/minicode/internal/docindex"
)

func TestSplitFnMD(t *testing.T) {
	path := filepath.Join("..", "..", "fn.md")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Skip("fn.md not present:", err)
	}
	pages := SplitMarkdownByHeadings(string(data))
	t.Logf("fn.md sections: %d", len(pages))
	if len(pages) < 50 {
		t.Fatalf("expected many sections from fn.md, got %d", len(pages))
	}

	entries := make([]*docindex.PageEntry, len(pages))
	for i, p := range pages {
		entries[i] = &docindex.PageEntry{
			PageNum:      p.PageNum,
			SectionTitle: p.SectionTitle,
			HeadingLevel: p.HeadingLevel,
			Labels:       []string{p.SectionTitle},
		}
	}
	sections := make([]docindex.SectionSource, len(pages))
	for i, p := range pages {
		sections[i] = docindex.SectionSource{
			PageNum:      p.PageNum,
			SectionTitle: p.SectionTitle,
			HeadingLevel: p.HeadingLevel,
			Text:         p.Text,
		}
	}
	merged := docindex.MergeSectionEntries(sections, entries)
	if len(merged) != len(pages) {
		t.Fatalf("merged=%d pages=%d", len(merged), len(pages))
	}

	// Sample titles
	for _, title := range []string{"创建应用", "开发指南", "Manifest", "HelloFnos"} {
		found := false
		for _, p := range pages {
			if p.SectionTitle == title || contains(p.SectionTitle, title) {
				found = true
				break
			}
		}
		if !found {
			t.Logf("warning: section title containing %q not found", title)
		}
	}
}

func contains(s, sub string) bool {
	return len(sub) == 0 || (len(s) >= len(sub) && (s == sub || len(s) > 0 && stringContains(s, sub)))
}

func stringContains(s, sub string) bool {
	for i := 0; i+len(sub) <= len(s); i++ {
		if s[i:i+len(sub)] == sub {
			return true
		}
	}
	return false
}
