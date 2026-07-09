package indexer

import (
	"testing"
)

func TestIsDocFile(t *testing.T) {
	tests := []struct {
		ext  string
		want bool
	}{
		{".md", true},
		{".MD", true},
		{".mdc", true},
		{".txt", true},
		{".pdf", true},
		{".docx", true},
		{".pptx", true},
		{".xlsx", true},
		{".go", false},
		{".ts", false},
		{".json", false},
		{".html", false},
	}
	for _, tt := range tests {
		if got := IsDocFile(tt.ext); got != tt.want {
			t.Errorf("IsDocFile(%q) = %v, want %v", tt.ext, got, tt.want)
		}
	}
}

func TestXMLToPlain(t *testing.T) {
	in := `<w:document><w:p><w:r><w:t>Hello</w:t></w:r><w:r><w:t> &amp; world</w:t></w:r></w:p></w:document>`
	got := xmlToPlain(in)
	want := "Hello & world"
	if got != want {
		t.Fatalf("xmlToPlain() = %q, want %q", got, want)
	}
}
