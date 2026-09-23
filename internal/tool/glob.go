package tool

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

type GlobTool struct{}

func (GlobTool) ID() string          { return "glob" }
func (GlobTool) Description() string { return "查找匹配 glob 模式的文件" }
func (GlobTool) Parameters() json.RawMessage {
	return json.RawMessage(`{
		"type": "object",
		"properties": {
			"pattern": {"type": "string", "description": "要匹配的 glob 模式（例如 **/*.go）"}
		},
		"required": ["pattern"]
	}`)
}

func (GlobTool) Execute(ctx context.Context, args json.RawMessage, tctx Context) (Result, error) {
	var input struct {
		Pattern string `json:"pattern"`
	}
	if err := json.Unmarshal(args, &input); err != nil {
		return Result{}, fmt.Errorf("parse args: %w", err)
	}

	pattern := input.Pattern
	var matches []string

	if strings.Contains(pattern, "**") {
		// filepath.Walk never leaves tctx.SessionDir, so this branch is
		// inherently sandboxed regardless of pattern content.
		patternParts := strings.Split(filepath.ToSlash(pattern), "/")
		filepath.Walk(tctx.SessionDir, func(path string, info os.FileInfo, err error) error {
			if err != nil || info.IsDir() {
				return nil
			}
			rel, _ := filepath.Rel(tctx.SessionDir, path)
			rel = filepath.ToSlash(rel)
			// Skip hidden dirs
			if strings.Contains(rel, "/.") {
				return nil
			}
			if matchGlobParts(patternParts, strings.Split(rel, "/")) {
				matches = append(matches, rel)
			}
			return nil
		})
	} else {
		// Simple pattern: use filepath.Glob, then reject any match that
		// resolves outside SessionDir (e.g. a pattern like "../../etc/*")
		// instead of silently letting it enumerate files outside the sandbox.
		absMatches, err := filepath.Glob(filepath.Join(tctx.SessionDir, pattern))
		if err != nil {
			return Result{}, fmt.Errorf("glob: %w", err)
		}
		sessionDir := filepath.Clean(tctx.SessionDir)
		for _, m := range absMatches {
			if !underDir(filepath.Clean(m), sessionDir) {
				continue
			}
			rel, _ := filepath.Rel(tctx.SessionDir, m)
			matches = append(matches, rel)
		}
	}

	if len(matches) == 0 {
		return Result{
			Title:  input.Pattern,
			Output: "未找到文件",
		}, nil
	}

	return Result{
		Title:  fmt.Sprintf("%s（%d 个文件）", input.Pattern, len(matches)),
		Output: LimitToolOutputForTool("glob", strings.Join(matches, "\n")),
	}, nil
}

// matchGlobParts matches path segments against pattern segments, where a "**"
// pattern segment matches zero or more path segments (any depth) and every
// other segment is matched against exactly one path segment via
// filepath.Match's normal single-segment glob rules (*, ?, character classes).
// This lets patterns like "src/**/*.go" or "**/sub/*.go" work, not just the
// single shape "**/<no-slash-pattern>" the previous TrimPrefix-based
// implementation supported.
func matchGlobParts(pattern, path []string) bool {
	if len(pattern) == 0 {
		return len(path) == 0
	}
	if pattern[0] == "**" {
		if matchGlobParts(pattern[1:], path) {
			return true
		}
		if len(path) > 0 && matchGlobParts(pattern, path[1:]) {
			return true
		}
		return false
	}
	if len(path) == 0 {
		return false
	}
	matched, _ := filepath.Match(pattern[0], path[0])
	if !matched {
		return false
	}
	return matchGlobParts(pattern[1:], path[1:])
}
