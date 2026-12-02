package session

import (
	"path/filepath"
	"testing"

	"github.com/prasenjeet-symon/minicode/internal/db"
)

func setupHistoryConfigTest(t *testing.T) *db.DB {
	t.Helper()
	database, err := db.OpenGlobal(filepath.Join(t.TempDir(), "config.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { database.Close() })
	return database
}

func TestHistoryConfig_Defaults(t *testing.T) {
	database := setupHistoryConfigTest(t)
	cfg, err := GetHistoryConfig(database)
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.CarryHistory || cfg.TaskSummaryThreshold != DefaultTaskSummaryRelevance {
		t.Fatalf("unexpected defaults: %+v", cfg)
	}
	// Nil database also yields defaults.
	cfg, err = GetHistoryConfig(nil)
	if err != nil || !cfg.CarryHistory {
		t.Fatalf("nil db defaults broken: %+v err=%v", cfg, err)
	}
}

func TestHistoryConfig_RoundTrip(t *testing.T) {
	database := setupHistoryConfigTest(t)
	in := &HistoryConfig{CarryHistory: false, TaskSummaryThreshold: 0.5}
	if err := SetHistoryConfig(database, in); err != nil {
		t.Fatal(err)
	}
	got, err := GetHistoryConfig(database)
	if err != nil {
		t.Fatal(err)
	}
	if got.CarryHistory || got.TaskSummaryThreshold != 0.5 {
		t.Fatalf("round trip mismatch: %+v", got)
	}
	// Upsert overwrites.
	if err := SetHistoryConfig(database, &HistoryConfig{CarryHistory: true, TaskSummaryThreshold: 0.4}); err != nil {
		t.Fatal(err)
	}
	got, _ = GetHistoryConfig(database)
	if !got.CarryHistory || got.TaskSummaryThreshold != 0.4 {
		t.Fatalf("upsert mismatch: %+v", got)
	}
}

func TestHistoryConfig_ThresholdClamped(t *testing.T) {
	database := setupHistoryConfigTest(t)
	// Out-of-range thresholds fall back to the default on write.
	if err := SetHistoryConfig(database, &HistoryConfig{CarryHistory: true, TaskSummaryThreshold: 5}); err != nil {
		t.Fatal(err)
	}
	got, _ := GetHistoryConfig(database)
	if got.TaskSummaryThreshold != DefaultTaskSummaryRelevance {
		t.Fatalf("threshold not clamped: %+v", got)
	}
}
