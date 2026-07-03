package server

import (
	"log/slog"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5/middleware"
)

// httpAccessLogger logs inbound HTTP requests at DEBUG. Non-200 responses are
// recorded; 200 OK is skipped to reduce noise from polling and SSE reconnects.
func httpAccessLogger(next http.Handler) http.Handler {
	return middleware.RequestLogger(httpDebugLogFormatter{})(next)
}

type httpDebugLogFormatter struct{}

func (httpDebugLogFormatter) NewLogEntry(r *http.Request) middleware.LogEntry {
	return &httpDebugLogEntry{request: r}
}

type httpDebugLogEntry struct {
	request *http.Request
}

func (e *httpDebugLogEntry) Write(status, bytes int, header http.Header, elapsed time.Duration, extra interface{}) {
	if status == http.StatusOK || e.request == nil {
		return
	}
	slog.Debug("http request",
		"method", e.request.Method,
		"path", e.request.URL.String(),
		"status", status,
		"bytes", bytes,
		"duration", elapsed,
	)
}

func (e *httpDebugLogEntry) Panic(v interface{}, stack []byte) {
	slog.Error("http panic", "recover", v, "stack", string(stack))
}
