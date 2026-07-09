package indexer

import "testing"

func TestCanAutoIndexBySection(t *testing.T) {
	if CanAutoIndexBySection(".pdf", []PageText{{PageNum: 1, Text: "x"}}) {
		t.Fatal("pdf should not auto-index")
	}
	if !CanAutoIndexBySection(".md", []PageText{{PageNum: 1, SectionTitle: "背景", Text: "body"}}) {
		t.Fatal("md with section title should auto-index")
	}
	if !CanAutoIndexBySection(".mdc", []PageText{{PageNum: 1, Text: "a"}, {PageNum: 2, Text: "b"}}) {
		t.Fatal("multi-section md should auto-index")
	}
	if CanAutoIndexBySection(".md", []PageText{{PageNum: 1, Text: "plain"}}) {
		t.Fatal("single-page md without headings should not auto-index")
	}
}

func TestAutoSectionLabels(t *testing.T) {
	page := PageText{
		PageNum:      2,
		SectionTitle: "方案设计 - 索引流程",
		Text:         "embedding semantic search pipeline",
	}
	corpus := PageCorpus{
		PageNum:  2,
		Keywords: []string{"embedding", "semantic", "pipeline", "search", "index"},
	}
	labels := AutoSectionLabels(page, corpus, "README.md")
	if len(labels) < 3 {
		t.Fatalf("expected multiple labels, got %v", labels)
	}
	if labels[0] != "方案设计 - 索引流程" {
		t.Fatalf("first label = %q, want section title", labels[0])
	}
}
