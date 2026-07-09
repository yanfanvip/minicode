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
