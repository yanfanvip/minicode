package db

import (
	"errors"
	"path/filepath"
	"testing"
	"time"
)

func TestIsBusyError(t *testing.T) {
	cases := []struct {
		err  error
		want bool
	}{
		{nil, false},
		{errors.New("database is locked (5) (SQLITE_BUSY)"), true},
		{errors.New("sql: database is closed"), false},
		{errors.New("near \"SELEC\": syntax error (1)"), false},
		{errors.New("database table is locked (6) (SQLITE_LOCKED)"), true},
	}
	for _, c := range cases {
		if got := IsBusyError(c.err); got != c.want {
			t.Fatalf("IsBusyError(%v) = %v, want %v", c.err, got, c.want)
		}
	}
}

func TestExecBusyRetry_RetriesUntilSuccess(t *testing.T) {
	oldBudget, oldDelay, oldMax := busyRetryBudget, busyRetryInitialDelay, busyRetryMaxDelay
	busyRetryBudget, busyRetryInitialDelay, busyRetryMaxDelay = time.Second, time.Millisecond, 5*time.Millisecond
	defer func() { busyRetryBudget, busyRetryInitialDelay, busyRetryMaxDelay = oldBudget, oldDelay, oldMax }()

	calls := 0
	err := execBusyRetry(func() error {
		calls++
		if calls < 3 {
			return errors.New("database is locked (5) (SQLITE_BUSY)")
		}
		return nil
	})
	if err != nil {
		t.Fatalf("expected success after retries, got %v", err)
	}
	if calls != 3 {
		t.Fatalf("calls = %d, want 3", calls)
	}
}

func TestExecBusyRetry_NoRetryOnOtherErrors(t *testing.T) {
	calls := 0
	wantErr := errors.New("constraint failed (19)")
	err := execBusyRetry(func() error {
		calls++
		return wantErr
	})
	if !errors.Is(err, wantErr) {
		t.Fatalf("err = %v, want %v", err, wantErr)
	}
	if calls != 1 {
		t.Fatalf("calls = %d, want 1", calls)
	}
}

func TestExecBusyRetry_BudgetExhausted(t *testing.T) {
	oldBudget, oldDelay, oldMax := busyRetryBudget, busyRetryInitialDelay, busyRetryMaxDelay
	busyRetryBudget, busyRetryInitialDelay, busyRetryMaxDelay = 20*time.Millisecond, time.Millisecond, 5*time.Millisecond
	defer func() { busyRetryBudget, busyRetryInitialDelay, busyRetryMaxDelay = oldBudget, oldDelay, oldMax }()

	calls := 0
	err := execBusyRetry(func() error {
		calls++
		return errors.New("database is locked (5) (SQLITE_BUSY)")
	})
	if err == nil || !IsBusyError(err) {
		t.Fatalf("expected busy error after budget exhausted, got %v", err)
	}
	if calls < 2 {
		t.Fatalf("calls = %d, want >= 2 retries", calls)
	}
}

// TestExecBusy_WaitsForWriter 端到端：另一连接持有写锁期间 ExecBusy 应重试
// 而不是立刻失败（复现「create assistant message: database is locked」）。
func TestExecBusy_WaitsForWriter(t *testing.T) {
	oldDelay, oldMax := busyRetryInitialDelay, busyRetryMaxDelay
	busyRetryInitialDelay, busyRetryMaxDelay = 10*time.Millisecond, 50*time.Millisecond
	defer func() { busyRetryInitialDelay, busyRetryMaxDelay = oldDelay, oldMax }()

	path := filepath.Join(t.TempDir(), "busy.db")
	writer, err := OpenWorkspace(path)
	if err != nil {
		t.Fatalf("open writer: %v", err)
	}
	defer writer.Close()
	other, err := OpenWorkspace(path)
	if err != nil {
		t.Fatalf("open reader: %v", err)
	}
	defer other.Close()

	if _, err := writer.Exec(`CREATE TABLE probe (v TEXT)`); err != nil {
		t.Fatalf("create table: %v", err)
	}

	tx, err := other.Begin()
	if err != nil {
		t.Fatalf("begin: %v", err)
	}
	if _, err := tx.Exec(`INSERT INTO probe (v) VALUES ('lock-holder')`); err != nil {
		t.Fatalf("hold write lock: %v", err)
	}
	go func() {
		time.Sleep(150 * time.Millisecond)
		_ = tx.Commit()
	}()

	if _, err := writer.ExecBusy(`INSERT INTO probe (v) VALUES ('writer')`); err != nil {
		t.Fatalf("ExecBusy should retry through the lock, got %v", err)
	}
}
