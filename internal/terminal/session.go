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

	// Connected indicates whether a WebSocket is actively attached to this
	// session. When true, the idle timeout uses ConnectedIdleTimeout (1 h);
	// when false (client disconnected), it uses DisconnectedIdleTimeout (5 min).
	Connected bool
	// DisconnectedAt records when the WebSocket disconnected; used to decide
	// whether to reap a disconnected session.
	DisconnectedAt time.Time

	// CommandHistory stores user-entered commands for up/down-arrow recall.
	CommandHistory []string
	historyIndex   int    // -1 means "at the bottom (new input)"
	pendingInput   string // accumulates input between Enter presses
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
		ID:             id,
		Cwd:            cwd,
		Output:         make(chan []byte, 64),
		ExitCode:       make(chan int, 1),
		ptmx:           ptmx,
		proc:           proc,
		platform:       platform,
		LastActive:     time.Now(),
		Connected:      true,
		CommandHistory: make([]string, 0, 64),
		historyIndex:   -1,
	}

	go s.readLoop()
	go s.waitLoop()
	return s, nil
}

// Write tracks user input for command history and refreshes idle timeout.
func (s *Session) Write(p []byte) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed || s.ptmx == nil {
		return io.ErrClosedPipe
	}
	s.LastActive = time.Now()
	// Track command lines for up/down-arrow history recall.
	s.captureCommandInput(p)
	_, err := s.ptmx.Write(p)
	return err
}

// Touch refreshes LastActive to keep the session from being reaped by the
// idle timeout. It is called on application-level heartbeats (client ping)
// so a session stays alive even when the user is only reading output.
func (s *Session) Touch() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.closed {
		s.LastActive = time.Now()
	}
}

// captureCommandInput accumulates user keyboard input and splits it into
// command lines on Enter (\r or \n), appending completed lines to history.
// Called with s.mu held.
func (s *Session) captureCommandInput(p []byte) {
	for _, b := range p {
		switch b {
		case '\r', '\n':
			line := s.pendingInput
			s.pendingInput = ""
			trimmed := trimCmdLine(line)
			if trimmed != "" {
				s.appendHistoryLocked(trimmed)
			}
		case '\x03': // Ctrl+C — discard current line
			s.pendingInput = ""
		case '\x15': // Ctrl-U — kill/clear current line
			s.pendingInput = ""
		case '\x7f', '\x08': // backspace
			if n := len(s.pendingInput); n > 0 {
				s.pendingInput = s.pendingInput[:n-1]
			}
		default:
			// Only printable bytes are meaningful command characters.
			if b >= 0x20 && b < 0x7f {
				s.pendingInput += string(b)
			}
		}
	}
}

// trimCmdLine trims leading/trailing whitespace from a captured line.
func trimCmdLine(s string) string {
	start := 0
	for start < len(s) && (s[start] == ' ' || s[start] == '\t') {
		start++
	}
	end := len(s)
	for end > start && (s[end-1] == ' ' || s[end-1] == '\t') {
		end--
	}
	return s[start:end]
}

// appendHistoryLocked dedupes and appends a command to history (mu held).
func (s *Session) appendHistoryLocked(line string) {
	if n := len(s.CommandHistory); n > 0 && s.CommandHistory[n-1] == line {
		return
	}
	const maxHistory = 500
	if len(s.CommandHistory) >= maxHistory {
		s.CommandHistory = s.CommandHistory[1:]
	}
	s.CommandHistory = append(s.CommandHistory, line)
	s.historyIndex = -1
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

// IsIdle returns true if the session should be reaped. The logic differs
// based on connection state:
//   - Connected: reaped after ConnectedIdleTimeout (1 h) of inactivity.
//   - Disconnected: reaped after DisconnectedIdleTimeout (5 min) since disconnect.
func (s *Session) IsIdle(connectedTimeout, disconnectedTimeout time.Duration) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.Connected {
		return time.Since(s.LastActive) > connectedTimeout
	}
	// Disconnected — check elapsed time since disconnect.
	return time.Since(s.DisconnectedAt) > disconnectedTimeout
}

// Disconnect marks the session as disconnected (WebSocket gone) so the reaper
// can use the shorter disconnected timeout.
func (s *Session) Disconnect() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.closed {
		s.Connected = false
		s.DisconnectedAt = time.Now()
	}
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

// HistoryPrev returns the previous command in history (towards older).
// Returns (entry, hasPrev, hasNext).
func (s *Session) HistoryPrev() (string, bool, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.CommandHistory) == 0 {
		return "", false, false
	}
	// If at bottom, start from the last entry.
	if s.historyIndex == -1 {
		s.historyIndex = len(s.CommandHistory) - 1
	} else if s.historyIndex > 0 {
		s.historyIndex--
	} else {
		// Already at oldest.
		return s.CommandHistory[0], false, len(s.CommandHistory) > 1
	}
	entry := s.CommandHistory[s.historyIndex]
	hasPrev := s.historyIndex > 0
	hasNext := true // there is always a "next" from a history entry
	return entry, hasPrev, hasNext
}

// HistoryNext returns the next command in history (towards newer).
// Returns (entry, hasPrev, hasNext). When returning to the bottom, entry is empty.
func (s *Session) HistoryNext() (string, bool, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if len(s.CommandHistory) == 0 || s.historyIndex == -1 {
		return "", false, false
	}
	s.historyIndex++
	if s.historyIndex >= len(s.CommandHistory) {
		// Back to bottom (empty input line).
		s.historyIndex = -1
		return "", len(s.CommandHistory) > 0, false
	}
	entry := s.CommandHistory[s.historyIndex]
	hasPrev := true
	hasNext := s.historyIndex < len(s.CommandHistory)-1
	return entry, hasPrev, hasNext
}
