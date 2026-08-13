//go:build !windows

package tool

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
)

// getUserShell returns the user's preferred shell.
func getUserShell() string {
	// Get user's shell from $SHELL environment variable
	shell := os.Getenv("SHELL")
	if shell != "" {
		return shell
	}

	// Fallback to bash or sh
	if _, err := os.Stat("/bin/bash"); err == nil {
		return "/bin/bash"
	}
	return "/bin/sh"
}

// newShellCommand creates a new exec.Cmd with proper shell and environment.
// On Unix, it uses the user's shell and explicitly sources .bashrc/.zshrc
// to ensure environment variables are loaded.
func newShellCommand(ctx context.Context, userCmd string, dir string) *exec.Cmd {
	shell := getUserShell()
	shellBase := filepath.Base(shell)

	// Build the command with proper shell and rc file loading
	var shellArgs []string
	var wrappedCmd string

	switch shellBase {
	case "bash":
		// Use non-interactive mode (-c) to avoid job-control ioctl warnings
		// when no real TTY is attached (e.g., exec.CommandContext).
		// Source .bashrc explicitly to load user environment.
		shellArgs = []string{"-c"}
		wrappedCmd = fmt.Sprintf(
			"[ -f ~/.bashrc ] && . ~/.bashrc 2>/dev/null; %s",
			userCmd,
		)
	case "zsh":
		// Use non-interactive mode (-c) to avoid job-control ioctl warnings
		// when no real TTY is attached (e.g., exec.CommandContext).
		// Source .zshrc explicitly to load user environment.
		shellArgs = []string{"-c"}
		wrappedCmd = fmt.Sprintf(
			"[ -f ~/.zshrc ] && . ~/.zshrc 2>/dev/null; %s",
			userCmd,
		)
	default:
		// For other shells (sh, fish, etc.), use -c without interactive mode
		shellArgs = []string{"-c"}
		wrappedCmd = userCmd
	}

	// Create the command
	cmd := exec.CommandContext(ctx, shell, shellArgs...)
	cmd.Dir = dir

	// Set Args to include shell name as argv[0] (standard practice)
	cmd.Args = append([]string{shell}, shellArgs...)
	cmd.Args = append(cmd.Args, wrappedCmd)

	// Ensure environment is inherited from parent process
	// This is important when the app is started from a terminal
	cmd.Env = os.Environ()

	return cmd
}
