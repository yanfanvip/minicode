package tool

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"time"
)

// newShellCommand is implemented in bash_unix.go and bash_windows.go

type BashTool struct{}

func (BashTool) ID() string          { return "bash" }
func (BashTool) Description() string { return "执行 shell 命令并返回输出" }
func (BashTool) Parameters() json.RawMessage {
	return json.RawMessage(`{
		"type": "object",
		"properties": {
			"command": {"type": "string", "description": "要执行的 shell 命令"},
			"timeout": {"type": "number", "description": "超时时间（秒），默认 120"}
		},
		"required": ["command"]
	}`)
}

func (BashTool) Execute(ctx context.Context, args json.RawMessage, tctx Context) (Result, error) {
	var input struct {
		Command string `json:"command"`
		Timeout int    `json:"timeout"`
	}
	if err := json.Unmarshal(args, &input); err != nil {
		return Result{}, fmt.Errorf("parse args: %w", err)
	}

	timeout := time.Duration(input.Timeout) * time.Second
	if timeout == 0 {
		timeout = 120 * time.Second
	}

	cmdCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	// Use platform-specific shell command setup
	// This ensures the user's shell is used and .bashrc is loaded
	cmd := newShellCommand(cmdCtx, input.Command, tctx.SessionDir)

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	err := cmd.Run()
	StripNestedMinicodeInSession(tctx.SessionDir)
	output := stdout.String()
	// Note: callgraph sync after bash is now handled by individual write/edit tools
	// when they modify source files, rather than doing a full sync here.
	if stderr.Len() > 0 {
		output += "\n" + stderr.String()
	}

	if err != nil && cmdCtx.Err() == context.DeadlineExceeded {
		output += "\n[命令执行超时]"
	}

	return Result{
		Title:  input.Command,
		Output: LimitToolOutputForTool("bash", output),
	}, nil
}