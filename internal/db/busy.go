package db

import (
	"database/sql"
	"strings"
	"time"
)

// Busy retry defaults: SQLite's own busy_timeout waits 5s per statement. That
// is not enough when another writer holds the write lock for longer (VACUUM
// rebuilds the whole file, batch writers hold it across large transactions), so
// write statements retry on top of that with a much longer budget.
var (
	// busyRetryBudget caps the total time spent retrying one statement.
	busyRetryBudget = 30 * time.Second
	// busyRetryInitialDelay is the first backoff step (doubles up to 1s).
	busyRetryInitialDelay = 100 * time.Millisecond
	busyRetryMaxDelay     = time.Second
)

// IsBusyError reports whether err is a SQLite lock contention error
// (SQLITE_BUSY / SQLITE_LOCKED, surfaced as "database is locked (5)
// (SQLITE_BUSY)" / "database table is locked").
//
// modernc.org/sqlite wraps the driver error with the code in the text, which
// is what every caller we have sees; matching the text keeps this dependency
// free (the driver package is imported for its side effect only).
func IsBusyError(err error) bool {
	if err == nil {
		return false
	}
	msg := strings.ToLower(err.Error())
	return strings.Contains(msg, "sqlite_busy") ||
		strings.Contains(msg, "sqlite_locked") ||
		strings.Contains(msg, "database is locked") ||
		strings.Contains(msg, "database table is locked")
}

// execBusyRetry runs fn and retries it while it fails with a SQLite busy
// error, up to busyRetryBudget. Statements must be single-statement writes:
// retrying is only safe when the failed attempt left no transaction open
// (explicit transactions must be retried as a whole by the caller).
func execBusyRetry(fn func() error) error {
	deadline := time.Now().Add(busyRetryBudget)
	delay := busyRetryInitialDelay
	for {
		err := fn()
		if err == nil || !IsBusyError(err) {
			return err
		}
		if time.Now().After(deadline) {
			return err
		}
		time.Sleep(delay)
		if delay < busyRetryMaxDelay {
			delay *= 2
			if delay > busyRetryMaxDelay {
				delay = busyRetryMaxDelay
			}
		}
	}
}

// ExecBusy executes a write statement, retrying on SQLite lock contention so a
// long-running writer (VACUUM, index rebuild) does not fail the agent loop.
func (d *DB) ExecBusy(query string, args ...any) (sql.Result, error) {
	var res sql.Result
	err := execBusyRetry(func() error {
		var execErr error
		res, execErr = d.Exec(query, args...)
		return execErr
	})
	return res, err
}
