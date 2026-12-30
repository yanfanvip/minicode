package indexer

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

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
