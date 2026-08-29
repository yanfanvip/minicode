package tool

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/prasenjeet-symon/minicode/internal/docindex"
	"github.com/prasenjeet-symon/minicode/internal/session"
)

func TestProjectContextTool_ID(t *testing.T) {
	tool := ProjectContextTool{}
	if tool.ID() != "project_context" {
		t.Fatalf("unexpected id: %s", tool.ID())
	}
}

func TestProjectContextTool_Execute_Overview_EmptyStores(t *testing.T) {
	tool := NewProjectContextTool(ProjectContextOpts{CallGraphOn: true})
	res, err := tool.Execute(context.Background(), json.RawMessage(`{}`), Context{
		SessionID:  session.SessionID("sess-1"),
		ProjectDir: "/tmp/ws",
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.Output == "" {
		t.Fatal("expected non-empty overview")
	}
}

func TestProjectContextTool_Execute_DocTree_EmptyStore(t *testing.T) {
	tool := NewProjectContextTool(ProjectContextOpts{})
	res, err := tool.Execute(context.Background(), mustJSON(map[string]any{"action": "doc_tree"}), Context{
		SessionID:  session.SessionID("sess-1"),
		ProjectDir: "/tmp/ws",
		SessionDir: "/tmp/ws",
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.Output == "" {
		t.Fatal("expected non-empty output")
	}
}

func TestProjectContextTool_Execute_Overview_Explicit(t *testing.T) {
	tool := NewProjectContextTool(ProjectContextOpts{CallGraphOn: true})
	action := "overview"
	res, err := tool.Execute(context.Background(), mustJSON(map[string]any{"action": action}), Context{
		SessionID:  session.SessionID("sess-1"),
		ProjectDir: "/tmp/ws",
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.Output == "" {
		t.Fatal("expected non-empty overview")
	}
}

func TestBuildProjectTree_aggregatesSectionsPerFile(t *testing.T) {
	entries := []*docindex.PageEntry{
		sectionEntry("/repo/docs/guide.md", 1, "Intro", "架构"),
		sectionEntry("/repo/docs/guide.md", 2, "Setup", "安装"),
		sectionEntry("/repo/docs/guide.md", 3, "Deep", "架构"),
		sectionEntry("/repo/docs/other.md", 1, "Solo", "笔记"),
	}

	tree := buildProjectTree("/repo", entries)
	docs, ok := tree["docs"].(map[string]any)
	if !ok {
		t.Fatalf("expected docs directory node, got %T", tree["docs"])
	}
	if len(docs) != 2 {
		t.Fatalf("expected 2 file leaves, got %d: %v", len(docs), docs)
	}

	guide, ok := docs["guide.md"].(*fileLeaf)
	if !ok {
		t.Fatalf("guide.md is %T, want *fileLeaf", docs["guide.md"])
	}
	if guide.Sections != 3 {
		t.Errorf("guide.md sections = %d, want 3", guide.Sections)
	}
	// Labels are unioned, and the duplicate "架构" appears once.
	if got := strings.Join(guide.Labels, ","); got != "架构,安装" {
		t.Errorf("guide.md labels = %q", got)
	}
}

// A many-sectioned file used to consume the whole per-folder budget and hide
// every sibling; the cap must count files.
func TestFormatProjectTree_perFolderCapCountsFiles(t *testing.T) {
	var entries []*docindex.PageEntry
	for i := 1; i <= 40; i++ {
		entries = append(entries, sectionEntry("/repo/docs/big.md", i, "S", "l"))
	}
	entries = append(entries, sectionEntry("/repo/docs/small.md", 1, "Solo", "l"))

	tree := buildProjectTree("/repo", entries)
	out := formatProjectTreeText("repo", tree, 0)

	if !strings.Contains(out, "big.md") {
		t.Error("big.md missing from tree")
	}
	if !strings.Contains(out, "small.md") {
		t.Error("small.md was crowded out by big.md's sections")
	}
	if strings.Contains(out, "more files") {
		t.Errorf("two files should not trip the per-folder cap:\n%s", out)
	}
}

func sectionEntry(docPath string, pageNum int, title string, labels ...string) *docindex.PageEntry {
	return &docindex.PageEntry{
		DocPath:      docPath,
		PageNum:      pageNum,
		SectionTitle: title,
		Labels:       labels,
	}
}
