//go:build !windows

package tool

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

// processAlive reports whether pid is a live (non-zombie) process.
func processAlive(t *testing.T, pid int) bool {
	t.Helper()
	b, err := os.ReadFile(fmt.Sprintf("/proc/%d/stat", pid))
	if err != nil {
		return false // gone entirely
	}
	// State is the first field after the parenthesized comm: "pid (comm) S ..."
	s := string(b)
	i := strings.LastIndex(s, ") ")
	if i < 0 {
		return false
	}
	return s[i+2] != 'Z'
}

func TestBashTool_CancelKillsProcessTree(t *testing.T) {
	if runtime.GOOS != "linux" {
		t.Skip("process-tree check reads /proc, linux only")
	}
	dir := t.TempDir()
	pidFile := filepath.Join(dir, "child.pid")

	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		time.Sleep(500 * time.Millisecond)
		cancel()
	}()

	// The shell spawns a background child (sleep) and waits. Cancelling must
	// kill the whole process group — the child must not survive as an orphan.
	cmd := fmt.Sprintf("sleep 30 & echo $! > %s; wait", pidFile)
	args := json.RawMessage(`{"command":` + strconv.Quote(cmd) + `}`)
	_, err := BashTool{}.Execute(ctx, args, Context{SessionDir: dir})
	if err == nil || !strings.Contains(err.Error(), "cancelled") {
		t.Fatalf("expected a cancellation error, got %v", err)
	}

	pidBytes, rerr := os.ReadFile(pidFile)
	if rerr != nil {
		t.Fatalf("child pid file not written: %v", rerr)
	}
	childPid, cerr := strconv.Atoi(strings.TrimSpace(string(pidBytes)))
	if cerr != nil {
		t.Fatalf("bad child pid %q: %v", pidBytes, cerr)
	}

	// Give the kernel a moment to reap, then assert the child is dead.
	deadline := time.Now().Add(3 * time.Second)
	for time.Now().Before(deadline) {
		if !processAlive(t, childPid) {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("child process %d (process group) survived cancellation", childPid)
}
