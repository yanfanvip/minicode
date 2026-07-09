package docindex

import (
	"strings"
	"testing"
)

func TestBuildSectionTreeAndParentNote(t *testing.T) {
	entries := []*PageEntry{
		{PageNum: 1, SectionTitle: "父章节", HeadingLevel: 1, Labels: []string{"父"}},
		{PageNum: 2, SectionTitle: "子章节一", HeadingLevel: 2, Labels: []string{"子1"}},
		{PageNum: 3, SectionTitle: "子章节二", HeadingLevel: 2, Labels: []string{"子2"}},
	}
	texts := map[int]string{
		1: "# 父章节\n\n父章节自己的介绍内容。",
		2: "# 子章节一\n\n" + strings.Repeat("这是子章节一的完整正文内容。", 8),
		3: "# 子章节二\n\n子章节二也有独立正文。",
	}
	root := buildSectionTree(entries, texts)
	if root == nil || len(root.children) != 1 {
		t.Fatalf("expected one top-level section, got %+v", root)
	}
	parent := root.children[0]
	if len(parent.children) != 2 {
		t.Fatalf("expected two child sections, got %d", len(parent.children))
	}

	order := postOrderSections(root)
	if len(order) != 3 || order[0].pageNum != 2 || order[2].pageNum != 1 {
		t.Fatalf("unexpected post-order: %v", []int{order[0].pageNum, order[1].pageNum, order[2].pageNum})
	}

	leaf := buildLeafSectionNoteContent("docs/a.md", entries[1], texts[2])
	if !strings.Contains(leaf, strings.Repeat("这是子章节一的完整正文内容。", 8)) {
		t.Fatalf("leaf note should contain full body")
	}

	parentNote := buildParentSectionNoteContent("docs/a.md", entries[0], texts[1], parent.children, map[int]string{
		2: "note-child-1",
		3: "note-child-2",
	})
	if !strings.Contains(parentNote, "子章节一") || !strings.Contains(parentNote, ".minicode/notes/note-child-1.md") {
		t.Fatalf("parent note missing child link: %q", parentNote)
	}
	if !strings.Contains(parentNote, "父章节自己的介绍") {
		t.Fatalf("parent note missing own content: %q", parentNote)
	}
	// Parent may include a short child preview, but not the full child body.
	if strings.Contains(parentNote, strings.Repeat("这是子章节一的完整正文内容。", 8)) {
		t.Fatalf("parent note should not duplicate full child body")
	}
	if !strings.Contains(parentNote, "…") {
		t.Fatalf("parent note should truncate child preview")
	}
}

func TestExcerptPlain(t *testing.T) {
	got := excerptPlain("# 标题行\n\n这是一段用于预览的正文内容。", 8)
	if got != "标题行 这是一段" {
		t.Fatalf("excerptPlain = %q", got)
	}
}
