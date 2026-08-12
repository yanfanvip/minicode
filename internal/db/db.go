package db

import (
	"context"
	"database/sql"
	"embed"
	"fmt"
	"log/slog"
	"time"

	_ "modernc.org/sqlite"

	"github.com/pressly/goose/v3"
)

//go:embed *.sql
var embedMigrations embed.FS

type DB struct {
	*sql.DB
}

func Open(path string) (*DB, error) {
	// synchronous(NORMAL) is the configuration WAL is designed for: commits stop
	// fsyncing the log and only the periodic checkpoint does. A power loss can cost
	// the last few transactions, never the database itself — the trade the index
	// build wants, since every batch commit was paying a flush.
	db, err := sql.Open("sqlite", path+"?_pragma=journal_mode(WAL)&_pragma=synchronous(NORMAL)&_pragma=foreign_keys(1)&_pragma=busy_timeout(5000)")
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}

	goose.SetLogger(goose.NopLogger())
	goose.SetDialect("sqlite3")

	gooseProvider, err := goose.NewProvider(goose.DialectSQLite3, db, embedMigrations)
	if err != nil {
		return nil, fmt.Errorf("create goose provider: %w", err)
	}

	_, err = gooseProvider.Up(context.Background())
	if err != nil {
		return nil, fmt.Errorf("run migrations: %w", err)
	}

	slog.Info("database opened", "path", path)
	return &DB{DB: db}, nil
}

// Vacuum reclaims unused space in the database.
// It first checkpoints the WAL to flush all pending writes, then runs VACUUM
// to rebuild the file. This shrinks the .db file after heavy insert/delete
// cycles (e.g. session/message rotation).
func (d *DB) Vacuum() error {
	if _, err := d.Exec("PRAGMA wal_checkpoint(TRUNCATE)"); err != nil {
		return fmt.Errorf("wal checkpoint: %w", err)
	}
	if _, err := d.Exec("VACUUM"); err != nil {
		return fmt.Errorf("vacuum: %w", err)
	}
	return nil
}

// ScheduledVacuum runs VACUUM periodically on the given interval.
// It blocks until ctx is cancelled and logs each run's duration.
func (d *DB) ScheduledVacuum(ctx context.Context, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			t0 := time.Now()
			if err := d.Vacuum(); err != nil {
				slog.Warn("scheduled vacuum failed", "err", err)
			} else {
				slog.Info("scheduled vacuum completed", "duration", time.Since(t0))
			}
		}
	}
}