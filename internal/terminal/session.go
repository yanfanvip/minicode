package terminal

import (
	"io"
	"log/slog"
	"os/exec"
	"sync"
	"time"
)

const DefaultCols = 120
const DefaultRows = 30

const defaultCols = DefaultCols
const defaultRows = DefaultRows

// Session is an interactive PTY-backed shell.
type Session struct {
	ID       string
	Cwd      string
	Output   chan []byte
	ExitCode chan int

	ptmx     ptyMaster
	proc     shellProc
	platform platformState

	mu         sync.Mutex
	closed     bool
	once       sync.Once
	LastActive time.Time // tracks last user input for idle timeout
}

func newSession(id, cwd string, cols, rows uint16) (*Session, error) {
	if cols == 0 {
		cols = defaultCols
	}
	if rows == 0 {
		rows = defaultRows
	}

	ptmx, proc, platform, err := startPTY(cwd, cols, rows)
	if err != nil {
		return nil, err
	}

	s := &Session{
		ID:         id,
		Cwd:        cwd,
		Output:     make(chan []byte, 64),
		ExitCode:   make(chan int, 1),
		ptmx:       ptmx,
		proc:       proc,
		platform:   platform,
		LastActive: time.Now(),
	}

	go s.readLoop()
	go s.waitLoop()
	return s, nil
}

func (s *Session) Write(p []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || s.ptmx == nil {
		return io.ErrClosedPipe
	}
	s.LastActive = time.Now()
	_, err := s.ptmx.Write(p)
	return err
}

func (s *Session) Resize(cols, rows uint16) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || s.ptmx == nil {
		return io.ErrClosedPipe
	}
	if cols == 0 || rows == 0 {
		return nil
	}
	return resizePTY(s.ptmx, cols, rows)
}

func (s *Session) Close() {
	s.once.Do(func() {
		s.mu.Lock()
		s.closed = true
		ptmx := s.ptmx
		proc := s.proc
		platform := s.platform
		s.ptmx = nil
		s.proc = nil
		s.mu.Unlock()

		platform.cleanup(proc)
		if ptmx != nil {
			_ = ptmx.Close()
		}
	})
}

// IsIdle returns true if no user input has been received within the given duration.
func (s *Session) IsIdle(timeout time.Duration) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return time.Since(s.LastActive) > timeout
}

func (s *Session) readLoop() {
	defer close(s.Output)
	buf := make([]byte, 4096)
	for {
		s.mu.Lock()
		ptmx := s.ptmx
		closed := s.closed
		s.mu.Unlock()
		if closed || ptmx == nil {
			return
		}
		n, err := ptmx.Read(buf)
		if n > 0 {
			chunk := make([]byte, n)
			copy(chunk, buf[:n])
			s.mu.Lock()
			closed := s.closed
			s.mu.Unlock()
			if closed {
				return
			}
			s.Output <- chunk
		}
		if err != nil {
			return
		}
	}
}

func (s *Session) waitLoop() {
	s.mu.Lock()
	proc := s.proc
	s.mu.Unlock()
	if proc == nil {
		return
	}
	err := proc.Wait()
	code := 0
	if err != nil {
		if exitErr, ok := err.(*exec.ExitError); ok {
			code = exitErr.ExitCode()
		} else {
			code = 1
		}
	}
	select {
	case s.ExitCode <- code:
	default:
	}
	s.Close()
	slog.Debug("terminal session exited", "id", s.ID, "code", code)
}
