package tool

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

type ReadTool struct{}

func (ReadTool) ID() string          { return "read" }
func (ReadTool) Description() string {
	return "Read file contents, or list a directory tree (default max_depth=3). For labeled project structure with topic tags, prefer codebase_map instead of read on directories."
}
func (ReadTool) Parameters() json.RawMessage {
	return json.RawMessage(`{
		"type": "object",
		"properties": {
			"path": {"type": "string", "description": "File or directory path"},
			"max_depth": {
				"type": "integer",
				"description": "When path is a directory, maximum depth to expand (default 3). Set to 0 for unlimited depth."
			},
			"offset": {"type": "number", "description": "Line offset to start reading from"},
			"limit": {"type": "number", "description": "Maximum number of lines to read"}
		},
		"required": ["path"]
	}`)
}

func (ReadTool) Execute(ctx context.Context, args json.RawMessage, tctx Context) (Result, error) {
	var input struct {
		Path     string `json:"path"`
		MaxDepth *int   `json:"max_depth"`
		Offset   int    `json:"offset"`
		Limit    int    `json:"limit"`
	}
	if err := json.Unmarshal(args, &input); err != nil {
		return Result{}, fmt.Errorf("parse args: %w", err)
	}

	path := input.Path
	if !filepath.IsAbs(path) {
		path = filepath.Join(tctx.SessionDir, path)
	}

	info, err := os.Stat(path)
	if err != nil {
		return Result{}, fmt.Errorf("stat %s: %w", path, err)
	}

	if info.IsDir() {
		maxDepth := defaultFilesystemTreeMaxDepth
		if input.MaxDepth != nil {
			maxDepth = resolveProjectTreeMaxDepth(input.MaxDepth)
		}
		out, err := formatFilesystemTree(path, maxDepth)
		if err != nil {
			return Result{}, fmt.Errorf("list dir: %w", err)
		}
		return Result{
			Title:  filepath.Base(path) + "/",
			Output: out,
		}, nil
	}

	data, err := os.ReadFile(path)
	if err != nil {
		return Result{}, fmt.Errorf("read file: %w", err)
	}

	lines := strings.Split(string(data), "\n")
	start := input.Offset
	if start > len(lines) {
		start = len(lines)
	}
	end := len(lines)
	if input.Limit > 0 && start+input.Limit < end {
		end = start + input.Limit
	}

	// Add line numbers
	var numbered []string
	for i := start; i < end; i++ {
		numbered = append(numbered, fmt.Sprintf("%6d\t%s", i+1, lines[i]))
	}

	return Result{
		Title:  filepath.Base(path),
		Output: strings.Join(numbered, "\n"),
	}, nil
}