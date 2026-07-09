package indexer

import (
	"strings"
	"testing"
)

func TestSplitMarkdownByHeadings(t *testing.T) {
	input := `# Architecture

Overview paragraph with enough content to avoid being merged away from the next section entirely.

## Authentication

JWT and session handling details for login flows.

## Caching

KV cache compaction strategy and token budgets.
`
	pages := SplitMarkdownByHeadings(input)
	if len(pages) < 3 {
		t.Fatalf("expected at least 3 sections, got %d", len(pages))
	}
	if pages[0].SectionTitle != "Architecture" {
		t.Fatalf("first section title = %q", pages[0].SectionTitle)
	}
	foundAuth := false
	for _, p := range pages {
		if strings.Contains(p.SectionTitle, "Authentication") {
			foundAuth = true
			if p.HeadingLevel != 2 {
				t.Fatalf("auth heading level = %d", p.HeadingLevel)
			}
		}
	}
	if !foundAuth {
		t.Fatal("missing Authentication section")
	}
}

func TestSplitMarkdownNoHeadings(t *testing.T) {
	pages := SplitMarkdownByHeadings("plain text without headings")
	if len(pages) != 1 {
		t.Fatalf("expected 1 page, got %d", len(pages))
	}
	if pages[0].PageNum != 1 {
		t.Fatalf("page num = %d", pages[0].PageNum)
	}
}

func TestSplitMarkdownIgnoresHeadingsInCodeFence(t *testing.T) {
	input := `# Real Section

Body text.

` + "```go\n# Not A Heading\nfunc main() {}\n```" + `

## Next Section

More content here.
`
	pages := SplitMarkdownByHeadings(input)
	if len(pages) < 2 {
		t.Fatalf("expected at least 2 sections, got %d", len(pages))
	}
	for _, p := range pages {
		if strings.Contains(p.SectionTitle, "Not A Heading") {
			t.Fatalf("code fence heading leaked into section title: %q", p.SectionTitle)
		}
	}
}

func TestSplitMarkdownSetextHeading(t *testing.T) {
	input := `Intro paragraph before setext heading.

Setext Title
============

Body under setext heading.

## ATX Section

More body.
`
	pages := SplitMarkdownByHeadings(input)
	foundSetext := false
	foundATX := false
	for _, p := range pages {
		if p.SectionTitle == "Setext Title" {
			foundSetext = true
		}
		if p.SectionTitle == "ATX Section" {
			foundATX = true
		}
	}
	if !foundSetext || !foundATX {
		t.Fatalf("missing setext/atx sections: %+v", pages)
	}
}

func TestSplitMarkdownManyHeadings(t *testing.T) {
	var b strings.Builder
	for i := 1; i <= 120; i++ {
		b.WriteString("## Section ")
		b.WriteString(strings.Repeat("X", 3))
		b.WriteString("\n\nContent for section ")
		b.WriteString(strings.Repeat("Y", 4))
		b.WriteString("\n\n")
	}
	pages := SplitMarkdownByHeadings(b.String())
	if len(pages) != 120 {
		t.Fatalf("expected 120 sections, got %d", len(pages))
	}
}

func TestSplitMarkdownPreamble(t *testing.T) {
	input := `Intro paragraph before any heading with sufficient length to remain meaningful on its own in the index.

## First Section

Section body content goes here with enough words.
`
	pages := SplitMarkdownByHeadings(input)
	if len(pages) < 2 {
		t.Fatalf("expected preamble + section, got %d", len(pages))
	}
	if pages[0].SectionTitle != "文档前言" {
		t.Fatalf("preamble title = %q", pages[0].SectionTitle)
	}
}
