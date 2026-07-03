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
func (BashTool) Description() string { return "Execute a shell command and return the output" }
func (BashTool) Parameters() json.RawMessage {
	return json.RawMessage(`{
		"type": "object",
		"properties": {
			"command": {"type": "string", "description": "The shell command to execute"},
			"timeout": {"type": "number", "description": "Timeout in seconds (default 120)"}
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

	startedAt := time.Now()
	err := cmd.Run()
	StripNestedMinicodeInSession(tctx.SessionDir)
	SyncCallGraphAfterBash(tctx, startedAt)
	output := stdout.String()
	if stderr.Len() > 0 {
		output += "\n" + stderr.String()
	}

	if err != nil && cmdCtx.Err() == context.DeadlineExceeded {
		output += "\n[command timed out]"
	}

	return Result{
		Title:  input.Command,
		Output: LimitToolOutput(output),
	}, nil
}