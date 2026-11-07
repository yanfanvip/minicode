package db

import (
	"context"
	"database/sql"
	"embed"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"time"

	_ "modernc.org/sqlite"

	"github.com/pressly/goose/v3"
)

//go:embed global/*.sql workspace/*.sql
var embedMigrations embed.FS

var (
	globalMigrations    fs.FS
	workspaceMigrations fs.FS
)

func init() {
	var err error
	globalMigrations, err = fs.Sub(embedMigrations, "global")
	if err != nil {
		panic("sub global migrations: " + err.Error())
	}
	workspaceMigrations, err = fs.Sub(embedMigrations, "workspace")
	if err != nil {
		panic("sub workspace migrations: " + err.Error())
	}
}

type DB struct {
	*sql.DB
}

// OpenGlobal opens the global config database (config.db) and runs its
// migrations. This database stores user-level preferences shared across
// projects: model preferences, provider configs, etc.
func OpenGlobal(path string) (*DB, error) {
	return openAndMigrate(path, globalMigrations)
}

// OpenWorkspace opens a workspace database (minicode.db) and runs its
// migrations. This database stores per-project data: sessions, call graph,
// notes, document index, agentic memory, etc.
func OpenWorkspace(path string) (*DB, error) {
	return openAndMigrate(path, workspaceMigrations)
}

// Open is kept for backward compatibility (tests). It uses the workspace
// migration set.
func Open(path string) (*DB, error) {
	return OpenWorkspace(path)
}

func openAndMigrate(path string, migrations fs.FS) (*DB, error) {
	db, err := openSQLite(path)
	if err != nil {
		return nil, err
	}

	// If the database was created by the old migration set (version < 100),
	// delete it and start fresh. This is simpler and more reliable than
	// trying to patch up legacy schemas column by column.
	if ver := currentGooseVersion(db); ver > 0 && ver < 100 {
		slog.Info("legacy database detected, recreating from scratch", "path", path, "version", ver)
		db.Close()
		if err := deleteDBFiles(path); err != nil {
			return nil, fmt.Errorf("delete legacy db: %w", err)
		}
		db, err = openSQLite(path)
		if err != nil {
			return nil, err
		}
	}

	goose.SetLogger(goose.NopLogger())
	goose.SetDialect("sqlite3")

	gooseProvider, err := goose.NewProvider(goose.DialectSQLite3, db, migrations)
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

// openSQLite opens a SQLite database with the standard pragmas.
func openSQLite(path string) (*sql.DB, error) {
	// synchronous(NORMAL) is the configuration WAL is designed for: commits stop
	// fsyncing the log and only the periodic checkpoint does. A power loss can cost
	// the last few transactions, never the database itself — the trade the index
	// build wants, since every batch commit was paying a flush.
	//
	// Performance pragmas:
	//   - cache_size: 10000 pages (~40MB) for better read caching
	//   - mmap_size: 256MB for memory-mapped I/O on reads
	//   - wal_autocheckpoint: 1000 pages to keep WAL file bounded
	//   - temp_store: MEMORY for temp tables/indexes (faster)
	db, err := sql.Open("sqlite", path+
		"?_pragma=journal_mode(WAL)"+
		"&_pragma=synchronous(NORMAL)"+
		"&_pragma=foreign_keys(1)"+
		"&_pragma=busy_timeout(5000)"+
		"&_pragma=cache_size(-10000)"+
		"&_pragma=mmap_size(268435456)"+
		"&_pragma=wal_autocheckpoint(1000)"+
		"&_pragma=temp_store(MEMORY)")
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}
	return db, nil
}

// currentGooseVersion returns the current goose migration version from the
// goose_db_version table. Returns 0 if the table does not exist or is empty.
func currentGooseVersion(db *sql.DB) int {
	var exists bool
	if err := db.QueryRow(
		"SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name='goose_db_version'",
	).Scan(&exists); err != nil || !exists {
		return 0
	}

	var ver int
	if err := db.QueryRow(
		"SELECT COALESCE(MAX(version_id), 0) FROM goose_db_version",
	).Scan(&ver); err != nil {
		return 0
	}
	return ver
}

// deleteDBFiles removes a SQLite database file and its WAL/SHM sidecar files.
func deleteDBFiles(path string) error {
	for _, suffix := range []string{"", "-wal", "-shm"} {
		if err := os.Remove(path + suffix); err != nil && !os.IsNotExist(err) {
			return fmt.Errorf("remove %s%s: %w", path, suffix, err)
		}
	}
	return nil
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
