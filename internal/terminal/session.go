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

// outputBufSize is the maximum number of output chunks kept in the ring buffer.
// When the buffer is full, the oldest chunks are discarded so the PTY read
// loop never blocks even if no WebSocket is attached.
const outputBufSize = 4096

// Session is an interactive PTY-backed shell.
type Session struct {
	ID        string
	Label     string
	Cwd       string
	ExitCode  chan int
	CreatedAt time.Time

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

	// connVersion is incremented each time a new WebSocket takes over the
	// session. The handler goroutines of the previous connection detect the
	// version change and exit cleanly so the new connection can proceed.
	connVersion uint64
	// connDone is closed when connVersion changes, signaling old handler
	// goroutines to stop.
	connDone chan struct{}

	// outputBuf is a fixed-size ring buffer that stores recent PTY output.
	// When no WebSocket is attached the readLoop writes here; on reconnect
	// the new handler replays the buffer so the user sees recent history.
	outputBuf   [][]byte
	outputHead  int   // index of the oldest entry
	outputCount int   // number of valid entries
	outputSeq   uint64 // monotonically increasing sequence number
	// outputNotify is a non-blocking signal channel. readLoop sends here
	// (non-blocking) after appending to the ring buffer so a waiting
	// connHandler wakes up promptly instead of polling.
	outputNotify chan struct{}
}

func newSession(id, cwd string, cols, rows uint16) (*Session, error) {
	if cols == 0 {
		cols = DefaultCols
	}
	if rows == 0 {
		rows = DefaultRows
	}

	ptmx, proc, platform, err := startPTY(cwd, cols, rows)
	if err != nil {
		return nil, err
	}

	now := time.Now()
	s := &Session{
		ID:           id,
		Cwd:          cwd,
		ExitCode:     make(chan int, 1),
		ptmx:         ptmx,
		proc:         proc,
		platform:     platform,
		LastActive:   now,
		Connected:    true,
		CreatedAt:    now,
		outputBuf:    make([][]byte, outputBufSize),
		outputNotify: make(chan struct{}, 1),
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

// IsIdle returns true if the session should be reaped.
// Connected sessions are NEVER reaped — the session stays alive as long as
// any WebSocket is attached. Only disconnected sessions are reaped after
// the given grace period since the last disconnect.
func (s *Session) IsIdle(disconnectedTimeout time.Duration) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.Connected {
		return false // connected sessions are never idle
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

// OutputNotify returns the notification channel that is signalled (non-blocking)
// whenever new data is appended to the ring buffer.
func (s *Session) OutputNotify() <-chan struct{} {
	return s.outputNotify
}

// ConsumeOutput returns the current sequence number for use with replayAndStream.
// The caller should store the returned value and pass a pointer to it.
//
// Deprecated: Use OldestBufferedSeq for new connections to ensure all buffered
// output (including initial shell prompt) is replayed. ConsumeOutput returns
// outputSeq which marks everything as "already read", causing the initial PTY
// output to be silently dropped when readLoop starts before the WebSocket
// handler calls ConsumeOutput.
func (s *Session) ConsumeOutput() uint64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.outputSeq
}

// OldestBufferedSeq returns the sequence number of the oldest entry still
// in the ring buffer. Use this as the initial readPos for ReplayAndStream so
// that all buffered output (including the shell prompt emitted before the
// WebSocket handler starts) is replayed to the new connection.
func (s *Session) OldestBufferedSeq() uint64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.outputCount == 0 {
		return s.outputSeq
	}
	return s.outputSeq - uint64(s.outputCount)
}

// SetLabel updates the session label.
func (s *Session) SetLabel(label string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.Label = label
}

// ConnVersion returns the current connection version and the done channel.
// The caller should select on done to detect when a new connection takes over.
func (s *Session) ConnInfo() (version uint64, done <-chan struct{}) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.connVersion, s.connDone
}

// appendOutput stores a chunk in the ring buffer and notifies any waiting
// consumer. The caller must hold s.mu.
func (s *Session) appendOutput(chunk []byte) {
	idx := (s.outputHead + s.outputCount) % outputBufSize
	if s.outputCount < outputBufSize {
		s.outputBuf[idx] = chunk
		s.outputCount++
	} else {
		// Buffer full — overwrite oldest.
		s.outputBuf[idx] = chunk
		s.outputHead = (s.outputHead + 1) % outputBufSize
	}
	s.outputSeq++
	// Non-blocking notify to wake up a waiting connHandler.
	select {
	case s.outputNotify <- struct{}{}:
	default:
	}
}

// ReplayAndStream sends buffered output to the writer, then continues
// streaming live output until the connection is evicted or closed.
// Returns when the session is evicted, closed, or the writer fails.
// readPos is updated in-place so the caller can track consumption.
func (s *Session) ReplayAndStream(w func([]byte) error, readPos *uint64, connDone <-chan struct{}) error {
	s.mu.Lock()
	seq := s.outputSeq
	s.mu.Unlock()
	slog.Debug("ReplayAndStream starting", "id", s.ID, "readPos", *readPos, "outputSeq", seq)
	// Phase 1: replay buffered output from the ring buffer.
	if err := s.drainRingBuf(w, readPos); err != nil {
		slog.Debug("ReplayAndStream drainRingBuf error", "id", s.ID, "err", err)
		return err
	}

	// Phase 2: stream live output from the ring buffer.
	for {
		// Wait for new data or eviction.
		select {
		case <-connDone:
			slog.Debug("ReplayAndStream exiting (connDone)", "id", s.ID)
			return nil
		case <-s.outputNotify:
		}
		if err := s.drainRingBuf(w, readPos); err != nil {
			slog.Debug("ReplayAndStream drainRingBuf error (live)", "id", s.ID, "err", err)
			return err
		}
	}
}

// drainRingBuf reads all unread chunks from the ring buffer and calls w for
// each. Caller must NOT hold s.mu. Updates *readPos.
func (s *Session) drainRingBuf(w func([]byte) error, readPos *uint64) error {
	for {
		s.mu.Lock()
		available := s.outputSeq - *readPos
		if available == 0 {
			s.mu.Unlock()
			return nil
		}
		// oldestUnread is the seq number of the oldest element still in the ring buffer.
		oldestUnread := s.outputSeq - uint64(s.outputCount)
		if *readPos < oldestUnread {
			// Data we wanted was overwritten — jump to oldest available.
			*readPos = oldestUnread
			available = s.outputSeq - *readPos
			if available == 0 {
				s.mu.Unlock()
				return nil
			}
		}
		// Index in ring buffer: position of *readPos relative to outputHead.
		// Position = *readPos - oldestUnread
		pos := int(*readPos - oldestUnread)
		idx := (s.outputHead + pos) % outputBufSize
		chunk := s.outputBuf[idx]
		*readPos++
		s.mu.Unlock()
		if err := w(chunk); err != nil {
			return err
		}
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
			chunk := make([]byte, n)
			copy(chunk, buf[:n])
			s.mu.Lock()
			closed := s.closed
			if closed {
				s.mu.Unlock()
				return
			}
			s.appendOutput(chunk)
			seq := s.outputSeq
			s.mu.Unlock()
			slog.Debug("terminal readLoop output", "id", s.ID, "bytes", n, "seq", seq)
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
	select {
	case s.ExitCode <- code:
	default:
	}
	s.Close()
	slog.Debug("terminal session exited", "id", s.ID, "code", code)
}
