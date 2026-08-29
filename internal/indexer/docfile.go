package indexer

import (
	"sort"
	"strings"
)

// docFileExtensions is the whitelist of file types indexed as project documents.
// Only text-based formats are supported — no PDF, Office, or binary formats.
var docFileExtensions = map[string]struct{}{
	".txt": {}, ".md": {}, ".mdc": {}, ".rst": {},
}

// IsDocFile reports whether ext (e.g. ".md") is an indexable document extension.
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
