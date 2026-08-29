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
		{".rst", true},
		{".txt", true},
		// Binary formats are no longer supported
		{".pdf", false},
		{".docx", false},
		{".pptx", false},
		{".xlsx", false},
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
