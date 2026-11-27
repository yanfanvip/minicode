package tool

import (
	"context"
	"encoding/json"
	"runtime"
	"strings"
	"testing"
	"time"
)

func TestBashTool_EmptyCommandRejected(t *testing.T) {
	_, err := BashTool{}.Execute(context.Background(), json.RawMessage(`{"command":""}`), Context{SessionDir: t.TempDir()})
	if err == nil {
		t.Fatal("expected an error for an empty command, got nil")
	}
}

func TestBashTool_NonZeroExitStaysCompleted(t *testing.T) {
	// A command that runs and exits non-zero is normal, informative tool
	// output (the model needs to see the failure), not a tool execution
	// error — it must still return a completed Result with a nil error.
	result, err := BashTool{}.Execute(context.Background(), json.RawMessage(`{"command":"exit 1"}`), Context{SessionDir: t.TempDir()})
	if err != nil {
		t.Fatalf("expected nil error for a normal non-zero exit, got %v", err)
	}
	_ = result
}

func TestBashTool_SpawnFailureReturnsError(t *testing.T) {
	// A SessionDir that doesn't exist makes the shell process fail to start
	// (chdir failure) before anything is captured to stdout/stderr — this
	// must surface as a real error, not a silent empty "success".
	result, err := BashTool{}.Execute(context.Background(), json.RawMessage(`{"command":"echo hi"}`), Context{SessionDir: "Z:\\definitely\\does\\not\\exist\\minicode-test"})
	if err == nil {
		t.Fatalf("expected an error when the shell fails to start, got result=%+v", result)
	}
	if !strings.Contains(err.Error(), "执行命令失败") {
		t.Fatalf("expected a clear execution-failure error, got %q", err.Error())
	}
}

// slowCommand returns a platform-specific command that runs long enough for a
// cancellation to land mid-execution.
func slowCommand() string {
	if runtime.GOOS == "windows" {
		return "ping -n 30 127.0.0.1 >NUL"
	}
	return "sleep 30"
}

func TestBashTool_CancelReturnsCancelledError(t *testing.T) {
	// Cancelling the context (tool stop button / session abort) must kill the
	// command and surface a recognizable "cancelled" error quickly — not wait
	// for the command to finish or the 120s default timeout.
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		time.Sleep(300 * time.Millisecond)
		cancel()
	}()
	start := time.Now()
	args := json.RawMessage(`{"command":"` + slowCommand() + `"}`)
	_, err := BashTool{}.Execute(ctx, args, Context{SessionDir: t.TempDir()})
	elapsed := time.Since(start)
	if err == nil || !strings.Contains(err.Error(), "cancelled") {
		t.Fatalf("expected a cancellation error, got %v", err)
	}
	if elapsed > 5*time.Second {
		t.Fatalf("cancel should return quickly, took %v", elapsed)
	}
}
