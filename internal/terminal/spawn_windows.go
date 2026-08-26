//go:build windows

package terminal

import (
	"fmt"
	"os"
	"unsafe"

	gopty "github.com/aymanbagabas/go-pty"
	"golang.org/x/sys/windows"
)

type winPTY struct {
	inner gopty.Pty
}

func (w *winPTY) Read(p []byte) (int, error)  { return w.inner.Read(p) }
func (w *winPTY) Write(p []byte) (int, error) { return w.inner.Write(p) }
func (w *winPTY) Close() error                { return w.inner.Close() }
func (w *winPTY) Resize(cols, rows uint16) error {
	return w.inner.Resize(int(cols), int(rows))
}

type winShell struct {
	cmd *gopty.Cmd
}

func (w *winShell) Wait() error {
	return w.cmd.Wait()
}

func (w *winShell) Pid() int {
	if w.cmd.Process == nil {
		return 0
	}
	return w.cmd.Process.Pid
}

func (w *winShell) Kill() error {
	if w.cmd.Process == nil {
		return nil
	}
	return w.cmd.Process.Kill()
}

func shellCommand() (string, []string) {
	comspec := os.Getenv("COMSPEC")
	if comspec == "" {
		comspec = `C:\Windows\System32\cmd.exe`
	}
	return comspec, nil
}

func startPTY(cwd, _ string, cols, rows uint16) (ptyMaster, shellProc, platformState, error) {
	shell, args := shellCommand()

	pt, err := gopty.New()
	if err != nil {
		return nil, nil, platformState{}, fmt.Errorf("create pty: %w", err)
	}

	if cols > 0 && rows > 0 {
		if err := pt.Resize(int(cols), int(rows)); err != nil {
			pt.Close()
			return nil, nil, platformState{}, fmt.Errorf("resize pty: %w", err)
		}
	}

	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		pt.Close()
		return nil, nil, platformState{}, fmt.Errorf("create job object: %w", err)
	}

	var info windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
	info.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	if _, err := windows.SetInformationJobObject(
		job,
		windows.JobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&info)),
		uint32(unsafe.Sizeof(info)),
	); err != nil {
		pt.Close()
		windows.CloseHandle(job)
		return nil, nil, platformState{}, fmt.Errorf("set job object limits: %w", err)
	}

	cmd := pt.Command(shell, args...)
	cmd.Dir = cwd
	cmd.Env = append(os.Environ(), "TERM=xterm-256color")

	if err := cmd.Start(); err != nil {
		pt.Close()
		windows.CloseHandle(job)
		return nil, nil, platformState{}, fmt.Errorf("start shell: %w", err)
	}

	procHandle, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE, false, uint32(cmd.Process.Pid))
	if err != nil {
		pt.Close()
		_ = cmd.Process.Kill()
		windows.CloseHandle(job)
		return nil, nil, platformState{}, fmt.Errorf("open process: %w", err)
	}
	if err := windows.AssignProcessToJobObject(job, procHandle); err != nil {
		windows.CloseHandle(procHandle)
		pt.Close()
		_ = cmd.Process.Kill()
		windows.CloseHandle(job)
		return nil, nil, platformState{}, fmt.Errorf("assign process to job: %w", err)
	}
	windows.CloseHandle(procHandle)

	return &winPTY{inner: pt}, &winShell{cmd: cmd}, platformState{job: job}, nil
}

func resizePTY(p ptyMaster, cols, rows uint16) error {
	return p.Resize(cols, rows)
}
