package indexer

import (
	"sort"
	"strings"
)

// docFileExtensions is the whitelist of file types indexed as project documents.
var docFileExtensions = map[string]struct{}{
	// Plain text / markdown
	".txt": {}, ".md": {}, ".mdc": {}, ".rst": {},
	// PDF
	".pdf": {},
	// Microsoft Word
	".doc": {}, ".docx": {},
	// Microsoft PowerPoint
	".ppt": {}, ".pptx": {},
	// Microsoft Excel
	".xls": {}, ".xlsx": {},
}

// IsDocFile reports whether ext (e.g. ".pdf") is an indexable document extension.
func IsDocFile(ext string) bool {
	_, ok := docFileExtensions[strings.ToLower(ext)]
	return ok
}

// DocFileExtensions returns the supported document extensions in sorted order.
func DocFileExtensions() []string {
	exts := make([]string, 0, len(docFileExtensions))
	for ext := range docFileExtensions {
		exts = append(exts, ext)
	}
	sort.Strings(exts)
	return exts
}
