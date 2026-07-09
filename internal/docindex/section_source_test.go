package docindex

import "testing"

func TestMergeSectionEntriesUsesExtractedInventory(t *testing.T) {
	sections := []SectionSource{
		{PageNum: 1, SectionTitle: "Intro", HeadingLevel: 1, Text: "# Intro\n\nbody"},
		{PageNum: 2, SectionTitle: "Setup", HeadingLevel: 2, Text: "## Setup\n\nmore"},
		{PageNum: 3, SectionTitle: "Usage", HeadingLevel: 2, Text: "## Usage\n\nend"},
	}
	entries := []*PageEntry{
		{PageNum: 1, Labels: []string{"Intro"}, SectionTitle: "Old Intro"},
	}
	merged := MergeSectionEntries(sections, entries)
	if len(merged) != 3 {
		t.Fatalf("expected 3 merged entries, got %d", len(merged))
	}
	if merged[1].SectionTitle != "Setup" {
		t.Fatalf("section 2 title = %q", merged[1].SectionTitle)
	}
	if len(merged[0].Labels) != 1 || merged[0].Labels[0] != "Intro" {
		t.Fatalf("labels not preserved: %+v", merged[0].Labels)
	}
}
