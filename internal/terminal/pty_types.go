package terminal

import "io"

// ptyMaster is the interactive side of a pseudo-terminal session.
type ptyMaster interface {
	io.ReadWriteCloser
	Resize(cols, rows uint16) error
}

// shellProc is the shell process attached to the PTY.
type shellProc interface {
	Wait() error
	Pid() int
	Kill() error
}
