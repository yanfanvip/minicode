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

// connState tracks a single WebSocket connection attached to a session.
// Multiple connections can share the same session (shared-view mode).
type connState struct {
	done     chan struct{} // closed when this connection is removed
	readPos  uint64       // ring buffer consumption cursor
	nextID   uint64       // unique connection ID within the session
	notifyCh chan struct{} // per-connection notification channel
}

// Done returns a channel that is closed when this connection is removed.
func (cs *connState) Done() <-chan struct{} {
	return cs.done
}

// ReadPos returns the connection's current read position in the ring buffer.
func (cs *connState) ReadPos() uint64 {
	return cs.readPos
}

// SetReadPos updates the connection's read position (used by ReplayAndStream).
func (cs *connState) SetReadPos(pos uint64) {
	cs.readPos = pos
}

// ID returns the unique connection ID within the session.
func (cs *connState) ID() uint64 {
	return cs.nextID
}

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

	// Connected indicates whether at least one WebSocket is actively attached
	// to this session. Connected sessions are never reaped by the idle timeout.
	Connected bool
	// DisconnectedAt records when the last WebSocket disconnected; used to
	// decide whether to reap a disconnected session.
	DisconnectedAt time.Time

	// conns tracks all active WebSocket connections to this session.
	// Each connection has its own done channel, readPos cursor, and
	// notification channel. New connections are added via AddConnection;
	// removed via RemoveConnection.
	conns      map[uint64]*connState
	nextConnID uint64 // monotonically increasing connection ID

	// outputBuf is a fixed-size ring buffer that stores recent PTY output.
	// When no WebSocket is attached the readLoop writes here; on reconnect
	// the new handler replays the buffer so the user sees recent history.
	outputBuf   [][]byte
	outputHead  int   // index of the oldest entry
	outputCount int   // number of valid entries
	outputSeq   uint64 // monotonically increasing sequence number
	// outputNotify is a non-blocking signal channel. readLoop sends here
	// (non-blocking) after appending to the ring buffer so waiting
	// connHandler goroutines wake up promptly instead of polling.
	outputNotify chan struct{}

	// closedCh is closed when Close() is called. All goroutines watching
	// this channel (ReplayAndStream, waitLoop) should exit promptly.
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
		ID:           id,
		Cwd:          cwd,
		ExitCode:     make(chan int, 1),
		ptmx:         ptmx,
		proc:         proc,
		platform:     platform,
		LastActive:   now,
		Connected:    true,
		CreatedAt:    now,
		conns:        make(map[uint64]*connState),
		outputBuf:    make([][]byte, outputBufSize),
		outputNotify: make(chan struct{}, 1),
		closedCh:     make(chan struct{}),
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
		// Signal all connections to stop so their goroutines exit cleanly.
		// This prevents goroutine leaks when multiple WebSocket connections
		// are attached to the same session.
		for _, cs := range s.conns {
			select {
			case <-cs.done:
				// already closed
			default:
				close(cs.done)
			}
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

// Disconnect marks the session as disconnected and signals all active
// connections to stop. This is called when the session is being reaped.
func (s *Session) Disconnect() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.closed {
		s.Connected = false
		s.DisconnectedAt = time.Now()
		// Signal all active connections to stop.
		for _, cs := range s.conns {
			select {
			case <-cs.done:
				// already closed
			default:
				close(cs.done)
			}
		}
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
	return s.oldestBufferedSeqLocked()
}

// oldestBufferedSeqLocked is the internal version that assumes s.mu is held.
func (s *Session) oldestBufferedSeqLocked() uint64 {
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

// AddConnection registers a new WebSocket connection to this session and
// returns a connState containing the connection's done channel, initial
// readPos (for ReplayAndStream), and per-connection notification channel.
// The caller must call RemoveConnection when done.
func (s *Session) AddConnection() *connState {
	s.mu.Lock()
	defer s.mu.Unlock()

	id := s.nextConnID
	s.nextConnID++

	cs := &connState{
		done:     make(chan struct{}),
		readPos:  s.oldestBufferedSeqLocked(),
		nextID:   id,
		notifyCh: make(chan struct{}, 1),
	}
	s.conns[id] = cs
	s.Connected = true
	s.DisconnectedAt = time.Time{}

	slog.Info("terminal session: connection added", "id", s.ID, "connID", id, "totalConns", len(s.conns))
	return cs
}

// RemoveConnection removes a WebSocket connection from this session.
// If no connections remain, the session is marked as disconnected.
func (s *Session) RemoveConnection(cs *connState) {
	s.mu.Lock()
	defer s.mu.Unlock()

	delete(s.conns, cs.nextID)
	close(cs.done)

	if len(s.conns) == 0 {
		s.Connected = false
		s.DisconnectedAt = time.Now()
		slog.Info("terminal session: all connections removed", "id", s.ID)
	} else {
		slog.Info("terminal session: connection removed", "id", s.ID, "connID", cs.nextID, "remainingConns", len(s.conns))
	}
}

// appendOutput stores a chunk in the ring buffer and notifies all waiting
// consumers. The caller must hold s.mu.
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
	// Non-blocking notify to wake up ALL waiting connHandler goroutines.
	select {
	case s.outputNotify <- struct{}{}:
	default:
	}
	// Also signal per-connection notify channels so each connection's
	// ReplayAndStream wakes up independently.
	for _, cs := range s.conns {
		select {
		case cs.notifyCh <- struct{}{}:
		default:
		}
	}
}

// ReplayAndStream sends buffered output to the writer, then continues
// streaming live output until the connection is removed or closed.
// Returns when the connection is removed, the session is closed, or the
// writer fails. readPos is updated in-place so the caller can track
// consumption.
func (s *Session) ReplayAndStream(w func([]byte) error, readPos *uint64, cs *connState) error {
	s.mu.Lock()
	seq := s.outputSeq
	s.mu.Unlock()
	slog.Debug("ReplayAndStream starting", "id", s.ID, "connID", cs.nextID, "readPos", *readPos, "outputSeq", seq)
	// Phase 1: replay buffered output from the ring buffer.
	if err := s.drainRingBuf(w, readPos); err != nil {
		slog.Debug("ReplayAndStream drainRingBuf error", "id", s.ID, "err", err)
		return err
	}

	// Phase 2: stream live output from the ring buffer.
	for {
		// Wait for new data or connection removal.
		select {
		case <-s.closedCh:
			// Session was closed (shell exited, cleanup, etc.).
			slog.Debug("ReplayAndStream exiting (session closed)", "id", s.ID, "connID", cs.nextID)
			return nil
		case <-cs.done:
			slog.Debug("ReplayAndStream exiting (conn removed)", "id", s.ID, "connID", cs.nextID)
			return nil
		case <-cs.notifyCh:
		case <-s.outputNotify:
		}
		if err := s.drainRingBuf(w, readPos); err != nil {
			slog.Debug("ReplayAndStream drainRingBuf error (live)", "id", s.ID, "connID", cs.nextID, "err", err)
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
	s.exitCodeOnce.Do(func() {
		s.exitCode = code
	})
	select {
	case s.ExitCode <- code:
	default:
	}
	s.Close()
	slog.Debug("terminal session exited", "id", s.ID, "code", code)
}

// ExitCodeValue returns the shell process exit code and whether it has been
// set. This is safe for multiple callers (e.g. multiple WebSocket handlers
// attached to the same session).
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
