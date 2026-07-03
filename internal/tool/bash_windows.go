//go:build windows

package tool

import (
	"context"
	"os"
	"os/exec"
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

	return cmd
}
