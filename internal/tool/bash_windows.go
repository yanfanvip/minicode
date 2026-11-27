//go:build windows

package tool

import (
	"context"
	"os"
	"os/exec"
	"strconv"
	"time"
)

// newShellCommand creates a new exec.Cmd with proper shell and environment on Windows.
// On Windows, cmd.exe reads environment from registry, so no special sourcing needed.
func newShellCommand(ctx context.Context, userCmd string, dir string) *exec.Cmd {
	comspec := os.Getenv("COMSPEC")
	if comspec == "" {
		comspec = `C:\Windows\System32\cmd.exe`
	}

	// /S strips leading/trailing quotes from the command
	// /C executes the command and terminates
	cmd := exec.CommandContext(ctx, comspec, "/S", "/C")
	cmd.Dir = dir

	// Set Args to include full command
	cmd.Args = []string{comspec, "/S", "/C", userCmd}

	// Ensure environment is inherited from parent process
	cmd.Env = os.Environ()

	// Kill the whole process tree on cancellation (taskkill /T), not just the
	// direct cmd.exe — otherwise child processes spawned by the command would
	// survive as orphans.
	cmd.Cancel = func() error {
		if cmd.Process == nil {
			return os.ErrProcessDone
		}
		kill := exec.Command("taskkill", "/T", "/F", "/PID", strconv.Itoa(cmd.Process.Pid))
		if err := kill.Run(); err != nil {
			return cmd.Process.Kill()
		}
		return nil
	}
	cmd.WaitDelay = 5 * time.Second

	return cmd
}
