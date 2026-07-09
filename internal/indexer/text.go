package indexer

import (
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// textExtensions is the set of file extensions treated as plain text or source code.
var textExtensions = map[string]struct{}{
	// Plain text / docs
	".txt": {}, ".md": {}, ".rst": {}, ".csv": {},
	// Web
	".html": {}, ".htm": {}, ".css": {}, ".scss": {}, ".sass": {},
	".xml": {}, ".vue": {}, ".svelte": {},
	// JS / TS ecosystem
	".js": {}, ".ts": {}, ".jsx": {}, ".tsx": {},
	// Systems / compiled
	".go": {}, ".c": {}, ".cpp": {}, ".cc": {}, ".h": {}, ".hpp": {},
	".rs": {}, ".cs": {}, ".java": {}, ".kt": {}, ".swift": {}, ".scala": {},
	// Scripting
	".py": {}, ".rb": {}, ".php": {}, ".sh": {}, ".bash": {}, ".zsh": {},
	// Config / data
	".yaml": {}, ".yml": {}, ".json": {}, ".toml": {}, ".ini": {}, ".sql": {},
}

var htmlTagRe = regexp.MustCompile(`<[^>]+>`)

// IsTextFile reports whether ext (e.g. ".go") is a supported text/code extension.
func IsTextFile(ext string) bool {
	_, ok := textExtensions[strings.ToLower(ext)]
	return ok
}

// ExtractTextFile reads a text or code file and returns page texts for indexing.
// Markdown files are split by heading structure; other files remain a single page.
func ExtractTextFile(filePath string) ([]PageText, error) {
	data, err := os.ReadFile(filePath)
	if err != nil {
		return nil, fmt.Errorf("read file %s: %w", filePath, err)
	}
	text := string(data)
	ext := strings.ToLower(filepath.Ext(filePath))
	switch ext {
	case ".html", ".htm", ".xml", ".vue", ".svelte":
		text = htmlTagRe.ReplaceAllString(text, " ")
	case ".md", ".mdc":
		return SplitMarkdownByHeadings(text), nil
	}
	return []PageText{{PageNum: 1, Text: text}}, nil
}
