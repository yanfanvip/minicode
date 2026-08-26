//go:build !windows

package terminal

import (
	"bytes"
	"os"
	"strconv"
	"syscall"
)

type platformState struct {
	pgid int
}

func (p platformState) cleanup(proc shellProc) {
	if p.pgid > 0 {
		_ = syscall.Kill(-p.pgid, syscall.SIGKILL)
	}
	if proc == nil {
		return
	}
	pid := proc.Pid()
	if pid > 0 {
		killDescendants(pid)
		_ = syscall.Kill(pid, syscall.SIGKILL)
		_ = proc.Kill()
	}
}

func killDescendants(root int) {
	for _, child := range childPIDs(root) {
		killDescendants(child)
		_ = syscall.Kill(child, syscall.SIGKILL)
	}
}

func childPIDs(ppid int) []int {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return nil
	}
	var kids []int
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		pid, err := strconv.Atoi(e.Name())
		if err != nil || pid <= 0 {
			continue
		}
		stat, err := os.ReadFile("/proc/" + e.Name() + "/stat")
		if err != nil {
			continue
		}
		if statParentPID(stat) == ppid {
			kids = append(kids, pid)
		}
	}
	return kids
}

func statParentPID(stat []byte) int {
	end := bytes.IndexByte(stat, ')')
	if end < 0 || end+2 >= len(stat) {
		return 0
	}
	rest := bytes.TrimSpace(stat[end+2:])
	for i := 0; i < 2; i++ {
		idx := bytes.IndexByte(rest, ' ')
		if idx < 0 {
			return 0
		}
		if i == 1 {
			ppid, err := strconv.Atoi(string(rest[:idx]))
			if err != nil {
				return 0
			}
			return ppid
		}
		rest = rest[idx+1:]
	}
	return 0
}
