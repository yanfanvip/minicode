package server

import (
	"net/http"
	"time"

	"github.com/go-chi/chi/v5/middleware"
)

// httpAccessLogger logs HTTP requests using chi's default format, but skips 200 OK
// responses to reduce noise from polling and SSE reconnects.
func httpAccessLogger(next http.Handler) http.Handler {
	return middleware.RequestLogger(non200LogFormatter{})(next)
}

type non200LogFormatter struct{}

func (non200LogFormatter) NewLogEntry(r *http.Request) middleware.LogEntry {
	return &non200LogEntry{
		entry: (&middleware.DefaultLogFormatter{}).NewLogEntry(r),
	}
}

type non200LogEntry struct {
	entry middleware.LogEntry
}

func (e *non200LogEntry) Write(status, bytes int, header http.Header, elapsed time.Duration, extra interface{}) {
	if status == http.StatusOK {
		return
	}
	e.entry.Write(status, bytes, header, elapsed, extra)
}

func (e *non200LogEntry) Panic(v interface{}, stack []byte) {
	e.entry.Panic(v, stack)
}
