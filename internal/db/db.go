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

	// Backfill columns that were added after the old consolidated
	// migration had already been applied on this database.
	// SQLite has no "ALTER TABLE ... ADD COLUMN IF NOT EXISTS", and
	// a second goose file cannot express "add this column only if
	// missing", so we check at open time before running goose.
	ensureColumns(db)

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
// by the old 58-file migration set. This allows the new consolidated migration
// to run cleanly. All SQL uses CREATE IF NOT EXISTS, so re-applying
// schema from version 0 is safe and idempotent.
//
// We DROP the table rather than DELETE rows because goose v3's SQLite3 dialect
// lacks a TableExists implementation. On startup, goose falls back to querying
// version_id=0 to detect the table; if version 0 is missing, goose thinks the
// table doesn't exist and attempts CREATE TABLE (without IF NOT EXISTS), which
// fails if the table structure already exists. Dropping the table lets goose
// recreate it cleanly.
//
// This must handle all cases where the table exists without a valid version-0
// sentinel row — including the empty-table case (maxVersion == 0) which can
// occur if the table was partially created or left behind by a prior failed
// migration attempt.
func resetLegacyGooseVersion(db *sql.DB) {
	// Check if the table exists at all.
	var tableExists bool
	if err := db.QueryRow(
		"SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name='goose_db_version'",
	).Scan(&tableExists); err != nil || !tableExists {
		// Table doesn't exist — fresh database, nothing to reset.
		return
	}

	// Check whether the required version-0 sentinel row is present. Goose v3
	// relies on this row to detect that the version table is already initialised;
	// without it, goose will try to CREATE TABLE and fail.
	var hasVersion0 bool
	if err := db.QueryRow(
		"SELECT EXISTS(SELECT 1 FROM goose_db_version WHERE version_id=0 LIMIT 1)",
	).Scan(&hasVersion0); err != nil {
		hasVersion0 = false
	}

	if hasVersion0 {
		// Table is healthy — let goose handle it normally.
		return
	}

	// Either the table is empty (stale after a failed migration) or it
	// carries legacy version rows without the required version-0 sentinel.
	// Drop the entire table so goose can recreate it from scratch.
	slog.Info("dropping goose_db_version table (missing version-0 sentinel)")
	if _, err := db.Exec("DROP TABLE IF EXISTS goose_db_version"); err != nil {
		slog.Warn("failed to drop goose_db_version", "err", err)
	}
}

// ensureColumns adds any columns that are missing from existing tables but are
// present in the current consolidated migration schema. This handles the case
// where an older consolidated migration has already been applied (goose version
// recorded), so goose skips re-running it and the new columns are never created.
//
// We run this before goose so that by the time goose checks its version table,
// any missing columns are already in place.
func ensureColumns(db *sql.DB) {
	type colDef struct {
		table  string
		column string
		ddl    string // full ALTER statement
	}
	// Only columns added after the first consolidated migration are listed
	// here. New columns added to the consolidated migration in the future
	// should also be listed here (in addition to the DDL) so that old
	// databases pick them up.
	additions := []colDef{
		{table: "session", column: "task_summary", ddl: "ALTER TABLE session ADD COLUMN task_summary TEXT NOT NULL DEFAULT ''"},
	}

	for _, a := range additions {
		// Skip if the table does not exist at all (will be created by goose).
		var tableExists int
		if err := db.QueryRow(
			"SELECT COUNT(*) FROM sqlite_master WHERE type='table' AND name=?", a.table,
		).Scan(&tableExists); err != nil || tableExists == 0 {
			continue // fresh database, goose will create the table
		}

		// Check whether the column already exists. PRAGMA table_info takes the
		// table name inline (no parameterised form); table names in the
		// additions slice are trusted internal constants, so inlining is safe.
		var colExists int
		rows, err := db.Query(
			fmt.Sprintf("SELECT count(*) FROM pragma_table_info('%s') WHERE name = ?", a.table),
			a.column,
		)
		if err != nil {
			slog.Warn("column existence check failed", "table", a.table, "column", a.column, "err", err)
			continue
		}
		if rows.Next() {
			_ = rows.Scan(&colExists)
		}
		rows.Close()
		if colExists > 0 {
			continue // already present
		}

		slog.Info("adding missing column", "table", a.table, "column", a.column)
		if _, err := db.Exec(a.ddl); err != nil {
			slog.Warn("failed to add missing column", "table", a.table, "column", a.column, "err", err)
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