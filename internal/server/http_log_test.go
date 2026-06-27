package server

import (
	"net/http"
	"testing"
	"time"
)

type captureLogEntry struct {
	wrote  bool
	status int
}

func (e *captureLogEntry) Write(status, bytes int, header http.Header, elapsed time.Duration, extra interface{}) {
	e.wrote = true
	e.status = status
}

func (e *captureLogEntry) Panic(v interface{}, stack []byte) {}

func TestNon200LogEntry_Write_SkipsOK(t *testing.T) {
	inner := &captureLogEntry{}
	entry := &non200LogEntry{entry: inner}
	entry.Write(http.StatusOK, 0, nil, time.Millisecond, nil)
	if inner.wrote {
		t.Fatal("expected 200 response to be skipped")
	}
}

func TestNon200LogEntry_Write_LogsError(t *testing.T) {
	inner := &captureLogEntry{}
	entry := &non200LogEntry{entry: inner}
	entry.Write(http.StatusNotFound, 0, nil, time.Millisecond, nil)
	if !inner.wrote || inner.status != http.StatusNotFound {
		t.Fatalf("expected 404 to be logged, got wrote=%v status=%d", inner.wrote, inner.status)
	}
}

func TestNon200LogFormatter_NewLogEntry_WriteDoesNotPanic(t *testing.T) {
	req, _ := http.NewRequest(http.MethodGet, "http://example.com/missing", nil)
	entry := non200LogFormatter{}.NewLogEntry(req)
	entry.Write(http.StatusNotFound, 12, nil, time.Millisecond, nil)
}
