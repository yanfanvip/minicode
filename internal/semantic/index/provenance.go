package semindex

import "time"

// Backend names recorded in symbol_index.source and call_index.source.
const (
	// SourceTreeSitter is the syntax-derived baseline: universal, fast, and an
	// approximation. Every fact is this until something better replaces it.
	SourceTreeSitter = "treesitter"
	// SourceGoTypes is Go's own type checker. Authoritative for the files it
	// covers, but only available where the Go toolchain and the module's
	// dependencies can be resolved.
	SourceGoTypes = "go-types"
	// SourceTSCompiler is the TypeScript compiler, which also covers JavaScript.
	// Full types, but it needs Node and the project's own dependencies installed.
	SourceTSCompiler = "ts-compiler"
	// SourcePySymtable is CPython's ast plus symtable: authoritative scoping with
	// no type information at all, since the standard library ships no type checker.
	SourcePySymtable = "py-symtable"
	// SourceClang is clang's semantic AST for C and C++. Needs a compilation
	// database to know the flags each file is built with.
	SourceClang = "clang"
)

// BackendStatus records what a backend achieved on the last build.
type BackendStatus struct {
	Directory    string
	Backend      string
	Available    bool
	Degraded     bool
	Detail       string
	FilesCovered int
	UpdatedAt    int64
}

// RecordBackendStatus stores one backend's outcome for a workspace.
func (s *Store) RecordBackendStatus(st BackendStatus) error {
	_, err := s.db.Exec(`
		INSERT INTO index_provenance (directory, backend, available, degraded, detail, files_covered, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(directory, backend) DO UPDATE SET
			available = excluded.available,
			degraded = excluded.degraded,
			detail = excluded.detail,
			files_covered = excluded.files_covered,
			updated_at = excluded.updated_at`,
		st.Directory, st.Backend, boolToInt(st.Available), boolToInt(st.Degraded),
		st.Detail, st.FilesCovered, time.Now().UnixMilli())
	return err
}

// BackendStatuses reports what each backend achieved, so an accuracy difference
// between two machines can be explained instead of guessed at.
func (s *Store) BackendStatuses(directory string) ([]BackendStatus, error) {
	rows, err := s.db.Query(`
		SELECT directory, backend, available, degraded, detail, files_covered, updated_at
		FROM index_provenance WHERE directory = ? ORDER BY backend`, directory)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []BackendStatus
	for rows.Next() {
		var st BackendStatus
		var available, degraded int
		if err := rows.Scan(&st.Directory, &st.Backend, &available, &degraded,
			&st.Detail, &st.FilesCovered, &st.UpdatedAt); err != nil {
			return nil, err
		}
		st.Available = available != 0
		st.Degraded = degraded != 0
		out = append(out, st)
	}
	return out, rows.Err()
}

// SourceCounts reports how many symbols came from each backend.
func (s *Store) SourceCounts(directory string) (map[string]int, error) {
	rows, err := s.db.Query(`
		SELECT source, COUNT(*) FROM symbol_index WHERE directory = ? GROUP BY source`, directory)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var src string
		var n int
		if err := rows.Scan(&src, &n); err != nil {
			return nil, err
		}
		out[src] = n
	}
	return out, rows.Err()
}

// DeleteFactsForFiles removes symbols, imports and calls for the given files, so a
// precise backend can replace a syntax approximation wholesale instead of trying to
// merge two views of the same file.
func (s *Store) DeleteFactsForFiles(directory string, files []string) error {
	if len(files) == 0 {
		return nil
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, table := range []string{"call_index", "import_index", "symbol_index"} {
		stmt, err := tx.Prepare(`DELETE FROM ` + table + ` WHERE directory = ? AND file_path = ?`)
		if err != nil {
			return err
		}
		for _, f := range files {
			if _, err := stmt.Exec(directory, f); err != nil {
				stmt.Close()
				return err
			}
		}
		stmt.Close()
	}
	return tx.Commit()
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}
