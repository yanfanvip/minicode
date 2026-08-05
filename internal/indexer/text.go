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

// ExtractTextFile reads a whitelisted document and returns page texts for indexing.
// Markdown files are split by heading structure; PDF/PPTX use one page per slide/page.
func ExtractTextFile(filePath string) ([]PageText, error) {
	ext := strings.ToLower(filepath.Ext(filePath))
	switch ext {
	case ".pdf":
		return extractPDF(filePath)
	case ".docx":
		return extractDOCX(filePath)
	case ".pptx":
		return extractPPTX(filePath)
	case ".xlsx":
		return extractXLSX(filePath)
	case ".doc", ".ppt", ".xls":
		return nil, unsupportedLegacyOffice(ext)
	default:
		return extractPlainTextFile(filePath)
	}
}

func extractPlainTextFile(filePath string) ([]PageText, error) {
	data, err := os.ReadFile(filePath)
	if err != nil {
		return nil, fmt.Errorf("read file %s: %w", filePath, err)
	}
	text := string(data)
	ext := strings.ToLower(filepath.Ext(filePath))
	switch ext {
	case ".html", ".htm", ".xml":
		text = htmlTagRe.ReplaceAllString(text, " ")
	case ".md", ".mdc":
		return SplitMarkdownByHeadings(text), nil
	case ".rst":
		return SplitRSTByHeadings(text), nil
	}
	return []PageText{{PageNum: 1, Text: text}}, nil
}
