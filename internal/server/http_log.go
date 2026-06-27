package server

import (
	"log"
	"net/http"
	"os"
	"runtime"
	"time"

	"github.com/go-chi/chi/v5/middleware"
)

// httpAccessLogger logs HTTP requests using chi's default format, but skips 200 OK
// responses to reduce noise from polling and SSE reconnects.
func httpAccessLogger(next http.Handler) http.Handler {
	return middleware.RequestLogger(non200LogFormatter{})(next)
}

type non200LogFormatter struct{}

// chi's DefaultLogFormatter requires a non-nil Logger; an empty struct panics in Write.
var accessLogInner = func() middleware.LogFormatter {
	noColor := runtime.GOOS == "windows"
	return &middleware.DefaultLogFormatter{
		Logger:  log.New(os.Stdout, "", log.LstdFlags),
		NoColor: noColor,
	}
}()

func (non200LogFormatter) NewLogEntry(r *http.Request) middleware.LogEntry {
	return &non200LogEntry{
		entry: accessLogInner.NewLogEntry(r),
	}
}

type non200LogEntry struct {
	entry middleware.LogEntry
}

func (e *non200LogEntry) Write(status, bytes int, header http.Header, elapsed time.Duration, extra interface{}) {
	if status == http.StatusOK || e.entry == nil {
		return
	}
	e.entry.Write(status, bytes, header, elapsed, extra)
}

func (e *non200LogEntry) Panic(v interface{}, stack []byte) {
	if e.entry == nil {
		return
	}
	e.entry.Panic(v, stack)
}
