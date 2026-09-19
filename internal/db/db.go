package db

import (
	"context"
	"database/sql"
	"embed"
	"fmt"
	"io/fs"
	"log/slog"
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

	// Migrate from the old 58-file goose migration set to the new consolidated
	// single-file migration. If goose_db_version has entries from the legacy
	// migrations, reset it so the new migration can run. All SQL is idempotent
	// (CREATE IF NOT EXISTS), so re-running from scratch is safe.
	resetLegacyGooseVersion(db)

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

// resetLegacyGooseVersion clears the goose version table if it was populated
// by the old 58-file migration set. This allows the new consolidated single-file
// migration to run cleanly. All SQL uses CREATE IF NOT EXISTS, so re-applying
// schema from version 0 is safe and idempotent.
func resetLegacyGooseVersion(db *sql.DB) {
	var maxVersion int64
	err := db.QueryRow("SELECT COALESCE(MAX(version_id), 0) FROM goose_db_version").Scan(&maxVersion)
	if err != nil {
		// Table doesn't exist yet — fresh database, nothing to reset.
		return
	}
	if maxVersion > 1 {
		slog.Info("resetting legacy goose migration versions", "max_version", maxVersion)
		if _, err := db.Exec("DELETE FROM goose_db_version"); err != nil {
			slog.Warn("failed to reset goose_db_version", "err", err)
		}
	}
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