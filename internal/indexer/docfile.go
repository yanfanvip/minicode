package indexer

import (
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
