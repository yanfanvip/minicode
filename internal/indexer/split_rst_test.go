package indexer

import "testing"

func TestSplitRSTByHeadings_underlineAndOverline(t *testing.T) {
	content := `Intro paragraph before any heading.

Getting Started
===============

Install the thing.

Configuration
-------------

Set the flag.

=========
Reference
=========

API details.
`
	pages := SplitRSTByHeadings(content)
	if len(pages) != 4 {
		t.Fatalf("expected preamble + 3 sections, got %d", len(pages))
	}

	want := []struct {
		title string
		level int
	}{
		{"文档前言", 0},
		{"Getting Started", 1},
		{"Configuration", 2},
		{"Reference", 3},
	}
	for i, w := range want {
		if pages[i].SectionTitle != w.title {
			t.Errorf("page %d title = %q, want %q", i+1, pages[i].SectionTitle, w.title)
		}
		if pages[i].HeadingLevel != w.level {
			t.Errorf("page %d level = %d, want %d", i+1, pages[i].HeadingLevel, w.level)
		}
		if pages[i].PageNum != i+1 {
			t.Errorf("page %d has PageNum %d", i+1, pages[i].PageNum)
		}
	}
}

// A lone adornment run between blank lines is a transition, not a section.
func TestSplitRSTByHeadings_transitionIsNotASection(t *testing.T) {
	content := `Title
=====

First part.

--------

Second part.
`
	pages := SplitRSTByHeadings(content)
	if len(pages) != 1 {
		t.Fatalf("expected 1 section, got %d: %+v", len(pages), pages)
	}
	if pages[0].SectionTitle != "Title" {
		t.Errorf("title = %q", pages[0].SectionTitle)
	}
}

func TestSplitRSTByHeadings_shortUnderlineIsNotASection(t *testing.T) {
	content := `A fairly long paragraph line
---

More text.
`
	pages := SplitRSTByHeadings(content)
	if len(pages) != 1 || pages[0].SectionTitle != "" {
		t.Fatalf("expected one untitled page, got %d: %+v", len(pages), pages)
	}
}

func TestSplitRSTByHeadings_cjkTitle(t *testing.T) {
	content := `项目概述
========

这是正文。
`
	pages := SplitRSTByHeadings(content)
	if len(pages) != 1 {
		t.Fatalf("expected 1 section, got %d", len(pages))
	}
	if pages[0].SectionTitle != "项目概述" {
		t.Errorf("title = %q", pages[0].SectionTitle)
	}
}

func TestCanAutoIndexBySection_rst(t *testing.T) {
	pages := SplitRSTByHeadings("Title\n=====\n\nBody.\n")
	if !CanAutoIndexBySection(".rst", pages) {
		t.Fatal("rst with headings should be auto-indexable")
	}
	if CanAutoIndexBySection(".pdf", pages) {
		t.Fatal("pdf must still go through the LLM path")
	}
}
