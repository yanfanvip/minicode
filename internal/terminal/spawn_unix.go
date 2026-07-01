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

func startPTY(cwd string, cols, rows uint16) (ptyMaster, shellProc, platformState, error) {
	shell, args := shellCommand()
	cmd := exec.Command(shell, args...)
	cmd.Dir = cwd
	cmd.Env = append(os.Environ(), "TERM=xterm-256color")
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
