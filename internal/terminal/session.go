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

// connState tracks the single WebSocket connection attached to a session.
// At most one connection is active per session. When it drops the session is
// NOT torn down immediately: it lingers for a grace period (driven by a
// periodic reaper) so the browser can reconnect with the same id on a blip.
type connState struct {
	done chan struct{} // closed when this connection is removed
}

// Done returns a channel that is closed when this connection is removed.
func (cs *connState) Done() <-chan struct{} {
	return cs.done
}

// Session is an interactive PTY-backed shell.
type Session struct {
	ID        string
	Label     string
	Cwd       string
	CreatedAt time.Time

	// DisconnectedAt records when the last WebSocket detached. It is zeroed on
	// (re)connect and set on RemoveConnection, so a periodic reaper can close
	// sessions abandoned beyond the grace period. Only meaningful when
	// Connected == false.
	DisconnectedAt time.Time

	ptmx     ptyMaster
	proc     shellProc
	platform platformState

	mu     sync.Mutex
	closed bool
	once   sync.Once

	// Connected indicates whether a WebSocket is currently attached to this
	// session. When it becomes false, the handler closes the session (and its
	// PTY shell) synchronously — the session never lingers after disconnect.
	Connected bool

	// conn holds the single active WebSocket connection to this session
	// ("follow the page" model — page closes, shell closes). See AddConnection.
	conn *connState

	// writeFn forwards PTY output straight to the attached WebSocket. It is
	// wired up by AddConnection, the only destination for PTY output since a
	// session never outlives its connection.
	writeFn func([]byte) error

	// closedCh is closed when Close() is called. All goroutines watching
	// this channel (readLoop, waitLoop) should exit promptly.
	closedCh chan struct{}

	// exitCode stores the shell process exit code after it terminates.
	// Populated by waitLoop; accessible via ExitCodeValue().
	exitCode     int
	exitCodeOnce sync.Once
}

func newSession(id, cwd, label string, cols, rows uint16) (*Session, error) {
	if cols == 0 {
		cols = DefaultCols
	}
	if rows == 0 {
		rows = DefaultRows
	}

	ptmx, proc, platform, err := startPTY(cwd, label, cols, rows)
	if err != nil {
		return nil, err
	}

	now := time.Now()
	s := &Session{
		ID:        id,
		Cwd:       cwd,
		ptmx:      ptmx,
		proc:      proc,
		platform:  platform,
		Connected: true,
		CreatedAt: now,
		conn:      nil,
		closedCh:  make(chan struct{}),
	}

	go s.readLoop()
	go s.waitLoop()

	return s, nil
}

// Write forwards user input to the PTY.
func (s *Session) Write(p []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || s.ptmx == nil {
		return io.ErrClosedPipe
	}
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
		// Signal the active connection to stop so its goroutines exit cleanly.
		if s.conn != nil {
			select {
			case <-s.conn.done:
				// already closed
			default:
				close(s.conn.done)
			}
			s.conn = nil
		}
		s.mu.Unlock()

		// Signal session-level closure to all goroutines watching closedCh.
		close(s.closedCh)

		platform.cleanup(proc)
		if ptmx != nil {
			_ = ptmx.Close()
		}
	})
}

// AddConnection registers the WebSocket connection attached to this session
// and wires PTY output to it via writeFn. It returns a connState containing
// the connection's done channel. The caller must call RemoveConnection when
// done.
//
// Only ONE connection is active per session. Reconnecting with the same id
// after a blip replaces the stale connection (see Manager.Create reuse).
func (s *Session) AddConnection(writeFn func([]byte) error) *connState {
	s.mu.Lock()
	defer s.mu.Unlock()

	// Replace any stale connection from a previous attach.
	if s.conn != nil {
		select {
		case <-s.conn.done:
			// already closed
		default:
			close(s.conn.done)
		}
	}

	cs := &connState{done: make(chan struct{})}
	s.conn = cs
	s.Connected = true
	s.DisconnectedAt = time.Time{}
	s.writeFn = writeFn

	slog.Info("terminal session: connection added", "id", s.ID)
	return cs
}

// RemoveConnection removes the WebSocket connection from this session. The
// session stays alive (with its PTY shell) until the reaper closes it after
// the grace period, so a transient disconnect followed by a reconnect with the
// same id keeps the shell intact.
func (s *Session) RemoveConnection(cs *connState) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if s.conn == cs {
		s.conn = nil
		s.Connected = false
		s.DisconnectedAt = time.Now()
		s.writeFn = nil
		slog.Info("terminal session: connection removed", "id", s.ID)
	}
	select {
	case <-cs.done:
		// already closed
	default:
		close(cs.done)
	}
}

func (s *Session) readLoop() {
	buf := make([]byte, 4096)
	slog.Debug("terminal readLoop started", "id", s.ID)
	for {
		s.mu.Lock()
		ptmx := s.ptmx
		closed := s.closed
		s.mu.Unlock()
		if closed || ptmx == nil {
			slog.Debug("terminal readLoop exiting (closed)", "id", s.ID)
			return
		}
		n, err := ptmx.Read(buf)
		if n > 0 {
			s.mu.Lock()
			closed := s.closed
			fn := s.writeFn
			if closed {
				s.mu.Unlock()
				return
			}
			chunk := make([]byte, n)
			copy(chunk, buf[:n])
			s.mu.Unlock()
			if fn != nil {
				// PTY output goes straight to the attached WebSocket. The
				// write is bounded (see server wsWriteTimeout) and a write
				// failure is ignored: the session stays disconnected
				// (reaped later) so a reconnect can resume the shell, and
				// the next chunk picks up whatever writeFn is current.
				_ = fn(chunk)
			}
		}
		if err != nil {
			slog.Debug("terminal readLoop exiting (err)", "id", s.ID, "err", err)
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
	s.exitCodeOnce.Do(func() {
		s.exitCode = code
	})
	s.Close()
	slog.Debug("terminal session exited", "id", s.ID, "code", code)
}

// ExitCodeValue returns the shell process exit code and whether it has been
// set. Safe for concurrent callers.
func (s *Session) ExitCodeValue() (int, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	select {
	case <-s.closedCh:
		return s.exitCode, true
	default:
		return 0, false
	}
}
