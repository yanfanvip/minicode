//go:build !windows

package terminal

import (
	"fmt"
	"os"
	"os/exec"
	"syscall"

	"github.com/creack/pty"
)

type unixPTY struct {
	f *os.File
}

func (u *unixPTY) Read(p []byte) (int, error)  { return u.f.Read(p) }
func (u *unixPTY) Write(p []byte) (int, error) { return u.f.Write(p) }
func (u *unixPTY) Close() error                { return u.f.Close() }
func (u *unixPTY) Resize(cols, rows uint16) error {
	return pty.Setsize(u.f, &pty.Winsize{Rows: rows, Cols: cols})
}

type unixShell struct {
	cmd *exec.Cmd
}

func (u *unixShell) Wait() error {
	return u.cmd.Wait()
}

func (u *unixShell) Pid() int {
	if u.cmd.Process == nil {
		return 0
	}
	return u.cmd.Process.Pid
}

func (u *unixShell) Kill() error {
	if u.cmd.Process == nil {
		return nil
	}
	return u.cmd.Process.Kill()
}

func shellCommand() (string, []string) {
	if sh := os.Getenv("SHELL"); sh != "" {
		return sh, nil
	}
	for _, candidate := range []string{"/bin/bash", "/bin/sh"} {
		if _, err := os.Stat(candidate); err == nil {
			return candidate, nil
		}
	}
	return "/bin/sh", nil
}

// sanitizeLabel removes characters that are not safe for a process name
// (limited to 15 bytes for /proc/PID/comm).
func sanitizeLabel(s string) string {
	b := make([]byte, 0, len(s))
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '-' || c == '_' {
			b = append(b, c)
		} else if c == ' ' {
			b = append(b, '-')
		}
		// skip other characters
	}
	// Truncate to 14 bytes (15th byte is NUL terminator for comm).
	if len(b) > 14 {
		b = b[:14]
	}
	return string(b)
}

func startPTY(cwd, label string, cols, rows uint16) (ptyMaster, shellProc, platformState, error) {
	shell, args := shellCommand()
	// Set argv[0] to a custom process name for ps/top visibility.
	// The shell binary remains the same; only the displayed name changes.
	var cmd *exec.Cmd
	if label != "" {
		processName := "minicode-" + sanitizeLabel(label)
		cmd = exec.Command(shell, args...)
		cmd.Args = append([]string{processName}, args...)
	} else {
		cmd = exec.Command(shell, args...)
	}
	cmd.Dir = cwd
	cmd.Env = append(os.Environ(), "TERM=xterm-256color")
	if label != "" {
		cmd.Env = append(cmd.Env, "MINICODE_LABEL="+label)
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}

	size := &pty.Winsize{Rows: rows, Cols: cols}
	ptmx, err := pty.StartWithSize(cmd, size)
	if err != nil {
		return nil, nil, platformState{}, fmt.Errorf("start pty: %w", err)
	}

	pgid, err := syscall.Getpgid(cmd.Process.Pid)
	if err != nil {
		pgid = cmd.Process.Pid
	}
	return &unixPTY{f: ptmx}, &unixShell{cmd: cmd}, platformState{pgid: pgid}, nil
}

func resizePTY(p ptyMaster, cols, rows uint16) error {
	return p.Resize(cols, rows)
}
