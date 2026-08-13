package server

import "log/slog"

func logLifecycle(msg string, args ...any) {
	slog.Info(msg, args...)
}

// cancelAllRunningLoops stops in-flight agent loops so shutdown does not wait on them.
func (s *Server) cancelAllRunningLoops() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for id, cancel := range s.running {
		if cancel != nil {
			cancel()
			n++
		}
		delete(s.running, id)
		delete(s.runningToken, id)
		delete(s.runningDir, id)
	}
	return n
}

func (s *Server) shutdownStep(msg string, fn func()) {
	logLifecycle(msg)
	fn()
}
