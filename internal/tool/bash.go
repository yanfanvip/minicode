package tool

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os/exec"
	"strings"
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
		Command string  `json:"command"`
		Timeout flexInt `json:"timeout"`
	}
	if err := json.Unmarshal(args, &input); err != nil {
		return Result{}, fmt.Errorf("parse args: %w", err)
	}
	if strings.TrimSpace(input.Command) == "" {
		return Result{}, fmt.Errorf("command 是必需的")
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

	if err != nil {
		if cmdCtx.Err() == context.DeadlineExceeded {
			output += "\n[命令执行超时]"
		} else if cmdCtx.Err() == context.Canceled {
			// 用户点了停止（工具级取消）或 agent 被 abort：
			// 进程树已由 cmd.Cancel 杀掉，返回可识别的取消错误，
			// 前端据此显示「已取消」状态。
			return Result{Title: input.Command}, fmt.Errorf("Request cancelled by user")
		} else if _, isExitErr := err.(*exec.ExitError); !isExitErr {
			// A non-zero exit status is normal, informative tool output (the
			// invoked command's own stderr/exit code, already captured above)
			// and must stay a ToolCompleted result. Anything else is the shell
			// process itself failing to run at all — e.g. chdir into a missing
			// SessionDir, or the shell binary missing/unexecutable — which
			// produces no stdout/stderr at all. Silently returning an empty
			// "successful" result here would hide that the command never ran.
			return Result{}, fmt.Errorf("执行命令失败: %w", err)
		}
	}

	return Result{
		Title:  input.Command,
		Output: LimitToolOutputForTool("bash", output),
	}, nil
}
