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

func (ReadTool) ID() string { return "read" }
func (ReadTool) Description() string {
	return "读取文件内容（支持 offset/limit 分页），或列出目录树（默认 max_depth=3）。"
}
func (ReadTool) Parameters() json.RawMessage {
	return json.RawMessage(`{
		"type": "object",
		"properties": {
			"path": {"type": "string", "description": "文件或目录路径（相对路径基于工作目录；省略子目录前缀时会自动纠正并提示）"},
			"max_depth": {
				"type": "integer",
				"description": "当路径是目录时，展开的最大深度（默认 3）。设为 0 表示无限制。"
			},
			"offset": {"type": "number", "description": "开始读取的行偏移量"},
			"limit": {"type": "number", "description": "要读取的最大行数（文件默认 70）"}
		},
		"required": ["path"]
	}`)
}

func (ReadTool) Execute(ctx context.Context, args json.RawMessage, tctx Context) (Result, error) {
	var input struct {
		Path     string   `json:"path"`
		MaxDepth *flexInt `json:"max_depth"`
		Offset   flexInt  `json:"offset"`
		Limit    flexInt  `json:"limit"`
	}
	if err := json.Unmarshal(args, &input); err != nil {
		return Result{}, fmt.Errorf("parse args: %w", err)
	}

	path, note := ResolveWorkspacePathRelaxed(tctx.SessionDir, tctx.ProjectDir, input.Path)

	info, err := os.Stat(path)
	if err != nil {
		return Result{}, fmt.Errorf("stat %s (resolved from %s): %w%s", path, input.Path, err, pathErrorHint(tctx.SessionDir, tctx.ProjectDir, path))
	}

	if info.IsDir() {
		maxDepth := defaultFilesystemTreeMaxDepth
		if input.MaxDepth != nil {
			maxDepth = resolveProjectTreeMaxDepth((*int)(input.MaxDepth))
		}
		out, err := formatFilesystemTree(path, maxDepth)
		if err != nil {
			return Result{}, fmt.Errorf("list dir: %w", err)
		}
		return Result{
			Title:  filepath.Base(path) + "/",
			Output: LimitToolOutputForTool("read", prependPathNote(note, out)),
		}, nil
	}

	data, err := os.ReadFile(path)
	if err != nil {
		return Result{}, fmt.Errorf("read file: %w", err)
	}

	lines := strings.Split(string(data), "\n")
	start := int(input.Offset)
	if start < 0 {
		start = 0
	}
	if start > len(lines) {
		start = len(lines)
	}
	limit := int(input.Limit)
	if limit <= 0 {
		limit = DefaultReadFileLineLimit
	}
	end := len(lines)
	if start+limit < end {
		end = start + limit
	}

	// Add line numbers
	var numbered []string
	for i := start; i < end; i++ {
		numbered = append(numbered, fmt.Sprintf("%6d\t%s", i+1, lines[i]))
	}
	out := strings.Join(numbered, "\n")
	if end < len(lines) {
		out += fmt.Sprintf("\n\n[%d more lines — use offset=%d to continue]", len(lines)-end, end)
	}

	return Result{
		Title:  filepath.Base(path),
		Output: LimitToolOutputForTool("read", prependPathNote(note, out)),
	}, nil
}
