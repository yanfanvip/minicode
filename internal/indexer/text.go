package indexer

import (
	"fmt"
	"os"
	"path/filepath"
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

// IsTextFile reports whether ext (e.g. ".go") is a supported text/code extension.
func IsTextFile(ext string) bool {
	_, ok := textExtensions[strings.ToLower(ext)]
	return ok
}

// ExtractTextFile reads a whitelisted document and returns page texts for indexing.
// Only Markdown/RST/TXT text files are supported.
func ExtractTextFile(filePath string) ([]PageText, error) {
	ext := strings.ToLower(filepath.Ext(filePath))
	switch ext {
	case ".md", ".mdc":
		data, err := os.ReadFile(filePath)
		if err != nil {
			return nil, fmt.Errorf("read file %s: %w", filePath, err)
		}
		return SplitMarkdownByHeadings(string(data)), nil
	case ".rst":
		data, err := os.ReadFile(filePath)
		if err != nil {
			return nil, fmt.Errorf("read file %s: %w", filePath, err)
		}
		return SplitRSTByHeadings(string(data)), nil
	default:
		return extractPlainTextFile(filePath)
	}
}

func extractPlainTextFile(filePath string) ([]PageText, error) {
	data, err := os.ReadFile(filePath)
	if err != nil {
		return nil, fmt.Errorf("read file %s: %w", filePath, err)
	}
	text := strings.TrimSpace(string(data))
	if text == "" {
		return nil, nil
	}
	return []PageText{
		{PageNum: 1, Text: text},
	}, nil
}
