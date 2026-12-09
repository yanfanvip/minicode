package tool

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
)

type WriteTool struct{}

func (WriteTool) ID() string            { return "write" }
func (WriteTool) PermitsParallel() bool { return false }
func (WriteTool) Description() string {
	return "将内容写入文件，如果文件不存在则创建"
}
func (WriteTool) Parameters() json.RawMessage {
	return json.RawMessage(`{
		"type": "object",
		"properties": {
			"path": {"type": "string", "description": "要写入的文件路径"},
			"content": {"type": "string", "description": "要写入的内容"}
		},
		"required": ["path", "content"]
	}`)
}

func (WriteTool) Execute(ctx context.Context, args json.RawMessage, tctx Context) (Result, error) {
	var input struct {
		Path    string `json:"path"`
		Content string `json:"content"`
	}
	if err := json.Unmarshal(args, &input); err != nil {
		return Result{}, fmt.Errorf("parse args: %w", err)
	}

	path, note := ResolveWorkspacePathRelaxed(tctx.SessionDir, tctx.ProjectDir, input.Path)
	if err := GuardWritablePath(tctx.SessionDir, tctx.ProjectDir, path); err != nil {
		return Result{}, err
	}

	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return Result{}, fmt.Errorf("create dirs: %w", err)
	}

	if err := os.WriteFile(path, []byte(input.Content), 0o644); err != nil {
		return Result{}, fmt.Errorf("write file: %w", err)
	}

	SyncCallGraphAfterWrite(tctx, path)

	return Result{
		Title:  filepath.Base(path),
		Output: prependPathNote(note, fmt.Sprintf("已写入 %d 字节到 %s", len(input.Content), path)),
	}, nil
}
