//go:build windows

package terminal

import (
	"golang.org/x/sys/windows"
)

type platformState struct {
	job windows.Handle
}

func (p platformState) cleanup(proc shellProc) {
	if p.job != 0 {
		windows.CloseHandle(p.job)
	}
	_ = proc.Kill()
}
