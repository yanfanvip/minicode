package semindex

import (
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/prasenjeet-symon/minicode/internal/callgraph"
	"github.com/prasenjeet-symon/minicode/internal/db"
)

// Store provides symbol/import/call index persistence.
type Store struct {
	db *db.DB
}

func NewStore(database *db.DB) *Store {
	return &Store{db: database}
}

func (s *Store) Stats(directory string) (symbols, imports, calls int, err error) {
	// D5: merge three COUNT queries into one.
	err = s.db.QueryRow(`
		SELECT
			(SELECT COUNT(*) FROM symbol_index WHERE directory = ?),
			(SELECT COUNT(*) FROM import_index WHERE directory = ?),
			(SELECT COUNT(*) FROM call_index WHERE directory = ?)`,
		directory, directory, directory).Scan(&symbols, &imports, &calls)
	if err != nil {
		return 0, 0, 0, fmt.Errorf("stats: %w", err)
	}
	return symbols, imports, calls, nil
}

func (s *Store) DeleteByDirectory(directory string) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, q := range []string{
		`DELETE FROM call_index WHERE directory = ?`,
		`DELETE FROM import_index WHERE directory = ?`,
		`DELETE FROM symbol_index WHERE directory = ?`,
	} {
		if _, err := tx.Exec(q, directory); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// FTS5 schema for symbol_search_fts, mirrored from db/workspace/100_init.sql.
// PurgeDirectory drops and recreates the table instead of deleting rows one by
// one, so these statements must stay in sync with the migration.
const (
	symbolFTSDropTable    = `DROP TABLE IF EXISTS symbol_search_fts`
	symbolFTSCreateTable  = `CREATE VIRTUAL TABLE IF NOT EXISTS symbol_search_fts USING fts5(symbol_id UNINDEXED, name, qualified_name, signature, doc, file_path, tokenize='unicode61')`
	symbolFTSDropTrigger  = `DROP TRIGGER IF EXISTS symbol_search_fts_delete`
	symbolFTSCreateTrigger = `CREATE TRIGGER IF NOT EXISTS symbol_search_fts_delete AFTER DELETE ON symbol_index BEGIN
		DELETE FROM symbol_search_fts WHERE symbol_id = old.id;
	END`
)

// PurgeDirectory removes all semantic index data for a workspace in a single
// transaction. Replaces the separate DeleteByDirectory + DeleteRelationsByDirectory
// + DeleteFileIndexByDirectory calls to reduce WAL writes and lock overhead.
//
// The symbol_index delete trigger removes one FTS row per deleted symbol via
// `WHERE symbol_id = old.id`, and symbol_id is UNINDEXED, so every row delete
// scans the whole FTS table: a full rebuild of a few thousand symbols spent
// ~7s in that O(n²) path (measured). Dropping the FTS table and its delete
// trigger first makes the purge a plain index scan — same measured result in
// ~90ms — after which the empty table and trigger are recreated in the same
// transaction (SQLite holds the write lock throughout, so no concurrent write
// can observe the missing table).
func (s *Store) PurgeDirectory(directory string) error {
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, q := range []string{
		symbolFTSDropTrigger,
		symbolFTSDropTable,
		`DELETE FROM call_index WHERE directory = ?`,
		`DELETE FROM import_index WHERE directory = ?`,
		`DELETE FROM symbol_relation WHERE directory = ?`,
		`DELETE FROM file_index WHERE directory = ?`,
		`DELETE FROM symbol_index WHERE directory = ?`,
		symbolFTSCreateTable,
		symbolFTSCreateTrigger,
	} {
		if strings.Contains(q, "?") {
			if _, err := tx.Exec(q, directory); err != nil {
				return err
			}
			continue
		}
		if _, err := tx.Exec(q); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *Store) DeleteSymbolsByFile(directory, filePath string) (int64, error) {
	res, err := s.db.Exec(`DELETE FROM symbol_index WHERE directory = ? AND file_path = ?`, directory, filePath)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

func (s *Store) DeleteImportsByFile(directory, filePath string) error {
	_, err := s.db.Exec(`DELETE FROM import_index WHERE directory = ? AND file_path = ?`, directory, filePath)
	return err
}

func (s *Store) DeleteCallsByFile(directory, filePath string) error {
	_, err := s.db.Exec(`DELETE FROM call_index WHERE directory = ? AND file_path = ?`, directory, filePath)
	return err
}

func (s *Store) GetSymbol(id int64) (*SymbolRecord, error) {
	row := s.db.QueryRow(`
		SELECT id, directory, language, package, name, qualified_name, kind, file_path, line, end_line,
		       signature, doc, start_byte, end_byte, created_at, updated_at
		FROM symbol_index WHERE id = ?`, id)
	return scanSymbol(row)
}

func (s *Store) SearchSymbols(f SearchFilter) ([]SymbolRecord, error) {
	if f.Limit <= 0 {
		f.Limit = 20
	}
	if f.Limit > 100 {
		f.Limit = 100
	}

	symbolCols := `id, directory, language, package, name, qualified_name, kind, file_path, line, end_line,
			       signature, doc, start_byte, end_byte, created_at, updated_at`

	// When text search is requested and FTS5 is available, use BM25 ranking.
	if f.Text != "" {
		if rows, err := s.searchSymbolsFTS(f, symbolCols); err == nil && len(rows) > 0 {
			return rows, nil
		}
		// Fallback to LIKE if FTS5 table is missing or empty.
		return s.searchSymbolsLike(f, symbolCols)
	}

	// No text query: simple listing with optional filters.
	query := `SELECT ` + symbolCols + ` FROM symbol_index WHERE directory = ?`
	args := []any{f.Directory}
	if f.Package != "" {
		query += ` AND package = ?`
		args = append(args, f.Package)
	}
	if f.File != "" {
		query += ` AND file_path LIKE ?`
		args = append(args, "%"+f.File+"%")
	}
	if f.Kind != "" {
		query += ` AND kind = ?`
		args = append(args, string(f.Kind))
	}
	query += ` ORDER BY package, name LIMIT ?`
	args = append(args, f.Limit)

	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, fmt.Errorf("search symbols: %w", err)
	}
	defer rows.Close()
	var out []SymbolRecord
	for rows.Next() {
		rec, err := scanSymbolRows(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *rec)
	}
	return out, rows.Err()
}

// searchSymbolsFTS uses the symbol_search_fts FTS5 table with BM25 ranking.
func (s *Store) searchSymbolsFTS(f SearchFilter, symbolCols string) ([]SymbolRecord, error) {
	// A1: Tokenize multi-word queries with per-token wildcards and OR.
	// "Doc Retrieve" → "Doc* OR Retrieve*" so each word matches independently.
	ftsQuery := buildFTSQuery(f.Text)

	baseQuery := `SELECT s.` + symbolCols + `
		FROM symbol_index s
		INNER JOIN symbol_search_fts fts ON fts.symbol_id = s.id
		WHERE symbol_search_fts MATCH ? AND s.directory = ?`
	args := []any{ftsQuery, f.Directory}

	if f.Package != "" {
		baseQuery += ` AND s.package = ?`
		args = append(args, f.Package)
	}
	if f.File != "" {
		baseQuery += ` AND s.file_path LIKE ?`
		args = append(args, "%"+f.File+"%")
	}
	if f.Kind != "" {
		baseQuery += ` AND s.kind = ?`
		args = append(args, string(f.Kind))
	}

	// BM25 ranking: negative scores so ORDER BY ASC gives best matches first.
	baseQuery += ` ORDER BY bm25(symbol_search_fts, 1.0, 0.5, 0.3, 0.2, 0.1) LIMIT ?`
	args = append(args, f.Limit)

	rows, err := s.db.Query(baseQuery, args...)
	if err != nil {
		return nil, fmt.Errorf("fts search symbols: %w", err)
	}
	defer rows.Close()
	var out []SymbolRecord
	for rows.Next() {
		rec, err := scanSymbolRows(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *rec)
	}
	return out, rows.Err()
}

// buildFTSQuery tokenizes multi-word input into per-token wildcards joined by OR.
// Single words keep the original prefix-match: "RunLoop" → "RunLoop*".
// Multi words split on whitespace and join with OR: "Doc Retrieve" → "Doc* OR Retrieve*".
func buildFTSQuery(text string) string {
	words := strings.Fields(strings.TrimSpace(text))
	if len(words) == 0 {
		return text + "*"
	}
	if len(words) == 1 {
		return words[0] + "*"
	}
	parts := make([]string, 0, len(words))
	for _, w := range words {
		parts = append(parts, w+"*")
	}
	return strings.Join(parts, " OR ")
}

// ScoredSymbol pairs a symbol record with its BM25 relevance score.
type ScoredSymbol struct {
	Symbol SymbolRecord
	Score  float64
}

// SearchSymbolsWithScore returns symbols with their BM25 score for result quality filtering (B1).
func (s *Store) SearchSymbolsWithScore(f SearchFilter) ([]ScoredSymbol, error) {
	if f.Limit <= 0 {
		f.Limit = 20
	}
	if f.Limit > 100 {
		f.Limit = 100
	}
	if f.Text == "" {
		recs, err := s.SearchSymbols(f)
		if err != nil {
			return nil, err
		}
		out := make([]ScoredSymbol, len(recs))
		for i, r := range recs {
			out[i] = ScoredSymbol{Symbol: r}
		}
		return out, nil
	}
	scoreCols := `s.id, s.directory, s.language, s.package, s.name, s.qualified_name, s.kind, s.file_path, s.line, s.end_line,
			       s.signature, s.doc, s.start_byte, s.end_byte, s.created_at, s.updated_at, bm25(symbol_search_fts, 1.0, 0.5, 0.3, 0.2, 0.1) AS rank`
	baseQuery := `SELECT ` + scoreCols + `
		FROM symbol_index s
		INNER JOIN symbol_search_fts fts ON fts.symbol_id = s.id
		WHERE symbol_search_fts MATCH ? AND s.directory = ?`
	ftsQuery := buildFTSQuery(f.Text)
	args := []any{ftsQuery, f.Directory}
	if f.Package != "" {
		baseQuery += ` AND s.package = ?`
		args = append(args, f.Package)
	}
	if f.File != "" {
		baseQuery += ` AND s.file_path LIKE ?`
		args = append(args, "%"+f.File+"%")
	}
	if f.Kind != "" {
		baseQuery += ` AND s.kind = ?`
		args = append(args, string(f.Kind))
	}
	baseQuery += ` ORDER BY rank LIMIT ?`
	args = append(args, f.Limit)
	rows, err := s.db.Query(baseQuery, args...)
	if err != nil {
		// Fallback to non-scored search.
		recs, ferr := s.SearchSymbols(f)
		if ferr != nil {
			return nil, ferr
		}
		out := make([]ScoredSymbol, len(recs))
		for i, r := range recs {
			out[i] = ScoredSymbol{Symbol: r}
		}
		return out, nil
	}
	defer rows.Close()
	var out []ScoredSymbol
	for rows.Next() {
		var r SymbolRecord
		var kind string
		var rank float64
		if err := rows.Scan(&r.ID, &r.Directory, &r.Language, &r.Package, &r.Name, &r.QualifiedName, &kind,
			&r.FilePath, &r.Line, &r.EndLine, &r.Signature, &r.Doc, &r.StartByte, &r.EndByte, &r.CreatedAt, &r.UpdatedAt, &rank); err != nil {
			return nil, err
		}
		r.Kind = callgraph.NodeKind(kind)
		out = append(out, ScoredSymbol{Symbol: r, Score: rank})
	}
	if len(out) == 0 {
		// FTS returned no results, try LIKE fallback.
		recs, _ := s.searchSymbolsLike(f, `id, directory, language, package, name, qualified_name, kind, file_path, line, end_line,
			       signature, doc, start_byte, end_byte, created_at, updated_at`)
		for _, r := range recs {
			out = append(out, ScoredSymbol{Symbol: r})
		}
	}
	return out, rows.Err()
}

// searchSymbolsLike is the original LIKE-based fallback.
func (s *Store) searchSymbolsLike(f SearchFilter, symbolCols string) ([]SymbolRecord, error) {
	query := `SELECT ` + symbolCols + ` FROM symbol_index WHERE directory = ?`
	args := []any{f.Directory}
	if f.Text != "" {
		pat := "%" + strings.ToLower(f.Text) + "%"
		query += ` AND (LOWER(name) LIKE ? OR LOWER(qualified_name) LIKE ? OR LOWER(signature) LIKE ? OR LOWER(doc) LIKE ? OR LOWER(file_path) LIKE ?)`
		args = append(args, pat, pat, pat, pat, pat)
	}
	if f.Package != "" {
		query += ` AND package = ?`
		args = append(args, f.Package)
	}
	if f.File != "" {
		query += ` AND file_path LIKE ?`
		args = append(args, "%"+f.File+"%")
	}
	if f.Kind != "" {
		query += ` AND kind = ?`
		args = append(args, string(f.Kind))
	}
	if f.Text != "" {
		query += `
		ORDER BY
		  CASE
		    WHEN LOWER(name) = LOWER(?) THEN 0
		    WHEN LOWER(name) LIKE LOWER(?) THEN 1
		    WHEN LOWER(file_path) LIKE ? THEN 2
		    ELSE 3
		  END, package, name`
		filePat := "%" + strings.ToLower(f.Text) + "%"
		args = append(args, f.Text, f.Text+"%", filePat)
	} else {
		query += ` ORDER BY package, name`
	}
	query += ` LIMIT ?`
	args = append(args, f.Limit)

	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, fmt.Errorf("search symbols: %w", err)
	}
	defer rows.Close()
	var out []SymbolRecord
	for rows.Next() {
		rec, err := scanSymbolRows(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *rec)
	}
	return out, rows.Err()
}

func (s *Store) ListSymbolsByDirectory(directory, pkg string, kind callgraph.NodeKind) ([]SymbolRecord, error) {
	q := `
		SELECT id, directory, language, package, name, qualified_name, kind, file_path, line, end_line,
		       signature, doc, start_byte, end_byte, created_at, updated_at
		FROM symbol_index WHERE directory = ?`
	args := []any{directory}
	if pkg != "" {
		q += ` AND package = ?`
		args = append(args, pkg)
	}
	if kind != "" {
		q += ` AND kind = ?`
		args = append(args, string(kind))
	}
	q += ` ORDER BY package, name LIMIT 500`
	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []SymbolRecord
	for rows.Next() {
		rec, err := scanSymbolRows(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *rec)
	}
	return out, rows.Err()
}

func (s *Store) LoadSymbolMap(directory string) (map[SymbolKey]int64, error) {
	rows, err := s.db.Query(`
		SELECT id, package, name FROM symbol_index WHERE directory = ?`, directory)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	m := make(map[SymbolKey]int64)
	for rows.Next() {
		var id int64
		var pkg, name string
		if err := rows.Scan(&id, &pkg, &name); err != nil {
			return nil, err
		}
		m[SymbolKey{Package: pkg, Name: name}] = id
	}
	return m, rows.Err()
}

// LoadMemberTypes maps a qualified member (package, Type.member) to its declared
// type. Chained member access needs it: resolving s.db.QueryRow means learning
// what Store.db is before QueryRow can be looked up anywhere.
func (s *Store) LoadMemberTypes(directory string) (map[SymbolKey]string, error) {
	rows, err := s.db.Query(`
		SELECT package, name, type_ref FROM symbol_index
		WHERE directory = ? AND type_ref <> ''`, directory)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make(map[SymbolKey]string)
	for rows.Next() {
		var pkg, name, typeRef string
		if err := rows.Scan(&pkg, &name, &typeRef); err != nil {
			return nil, err
		}
		out[SymbolKey{Package: pkg, Name: name}] = typeRef
	}
	return out, rows.Err()
}

// LoadPackageDirs maps each indexed source directory to the package declared in
// it. Import binding uses this so an import path resolves to the package name the
// index actually stores, even when the two differ.
func (s *Store) LoadPackageDirs(directory string) (map[string]string, error) {
	rows, err := s.db.Query(`
		SELECT DISTINCT package, file_path FROM symbol_index WHERE directory = ?`, directory)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make(map[string]string)
	for rows.Next() {
		var pkg, file string
		if err := rows.Scan(&pkg, &file); err != nil {
			return nil, err
		}
		if pkg == "" || file == "" {
			continue
		}
		if i := strings.LastIndex(file, "/"); i > 0 {
			out[file[:i]] = pkg
		}
	}
	return out, rows.Err()
}

// sourceOrDefault keeps the baseline name explicit rather than storing an empty
// string that later has to be interpreted.
func sourceOrDefault(src string) string {
	if src == "" {
		return SourceTreeSitter
	}
	return src
}

// sqlChunk keeps IN clauses under SQLite's bound-parameter limit.
const sqlChunk = 400

// LoadSymbolMapForRefs loads only the symbols a single file can resolve against:
// every symbol in the given packages, plus every symbol anywhere in the
// workspace whose name is one of names — and, for qualified names, whose
// trailing segment is one of names. The trailing-segment match mirrors the
// resolver's methodsByPkg fallback: symbol names are stored qualified
// ("Pipeline.Run") while a reference arrives bare ("Run"), so an exact name
// match alone drops precisely the cross-package method calls that
// resolveInType is asked to find, leaving their callers unreachable.
func (s *Store) LoadSymbolMapForRefs(directory string, packages, names []string) (map[SymbolKey]int64, error) {
	m := make(map[SymbolKey]int64)
	collect := func(query string, args []any) error {
		rows, err := s.db.Query(query, args...)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var id int64
			var pkg, name string
			if err := rows.Scan(&id, &pkg, &name); err != nil {
				return err
			}
			m[SymbolKey{Package: pkg, Name: name}] = id
		}
		return rows.Err()
	}

	placeholders := func(n int) string {
		return strings.TrimSuffix(strings.Repeat("?,", n), ",")
	}

	for start := 0; start < len(packages); start += sqlChunk {
		end := start + sqlChunk
		if end > len(packages) {
			end = len(packages)
		}
		chunk := packages[start:end]
		args := make([]any, 0, len(chunk)+1)
		args = append(args, directory)
		for _, v := range chunk {
			args = append(args, v)
		}
		query := fmt.Sprintf(
			`SELECT id, package, name FROM symbol_index WHERE directory = ? AND package IN (%s)`,
			placeholders(len(chunk)))
		if err := collect(query, args); err != nil {
			return nil, err
		}
	}

	// The name predicate is evaluated twice per row set — exact and trailing
	// segment — so each chunk binds its values twice.
	const trailingSegment = `replace(name, rtrim(name, replace(name, '.', '')), '')`
	for start := 0; start < len(names); start += sqlChunk {
		end := start + sqlChunk
		if end > len(names) {
			end = len(names)
		}
		chunk := names[start:end]
		args := make([]any, 0, 2*len(chunk)+1)
		args = append(args, directory)
		for _, v := range chunk {
			args = append(args, v)
		}
		for _, v := range chunk {
			args = append(args, v)
		}
		query := fmt.Sprintf(
			`SELECT id, package, name FROM symbol_index WHERE directory = ? AND (
				name IN (%s) OR (instr(name, '.') > 0 AND %s IN (%s)))`,
			placeholders(len(chunk)), trailingSegment, placeholders(len(chunk)))
		if err := collect(query, args); err != nil {
			return nil, err
		}
	}
	return m, nil
}

func (s *Store) CalleesOf(symbolID int64, limit int) ([]CallRecord, []SymbolRecord, error) {
	if limit <= 0 {
		limit = 50
	}
	rows, err := s.db.Query(`
		SELECT c.id, c.directory, c.caller_symbol_id, c.callee_symbol_id, c.call_type, c.file_path, c.line,
		       c.start_byte, c.end_byte, c.created_at,
		       s.id, s.directory, s.language, s.package, s.name, s.qualified_name, s.kind, s.file_path,
		       s.line, s.end_line, s.signature, s.doc, s.start_byte, s.end_byte, s.created_at, s.updated_at
		FROM call_index c
		JOIN symbol_index s ON s.id = c.callee_symbol_id
		WHERE c.caller_symbol_id = ?
		ORDER BY c.call_type, s.package, s.name
		LIMIT ?`, symbolID, limit)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	return scanCallJoinRows(rows)
}

func (s *Store) CallersOf(symbolID int64, limit int) ([]CallRecord, []SymbolRecord, error) {
	if limit <= 0 {
		limit = 50
	}
	rows, err := s.db.Query(`
		SELECT c.id, c.directory, c.caller_symbol_id, c.callee_symbol_id, c.call_type, c.file_path, c.line,
		       c.start_byte, c.end_byte, c.created_at,
		       s.id, s.directory, s.language, s.package, s.name, s.qualified_name, s.kind, s.file_path,
		       s.line, s.end_line, s.signature, s.doc, s.start_byte, s.end_byte, s.created_at, s.updated_at
		FROM call_index c
		JOIN symbol_index s ON s.id = c.caller_symbol_id
		WHERE c.callee_symbol_id = ?
		ORDER BY c.call_type, s.package, s.name
		LIMIT ?`, symbolID, limit)
	if err != nil {
		return nil, nil, err
	}
	defer rows.Close()
	return scanCallJoinRows(rows)
}

func (s *Store) ListImports(directory, filePath string) ([]ImportRecord, error) {
	rows, err := s.db.Query(`
		SELECT id, directory, file_path, import_path, alias, line, is_stdlib, created_at, updated_at
		FROM import_index WHERE directory = ? AND file_path = ?
		ORDER BY line`, directory, filePath)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ImportRecord
	for rows.Next() {
		var r ImportRecord
		var std int
		if err := rows.Scan(&r.ID, &r.Directory, &r.FilePath, &r.ImportPath, &r.Alias, &r.Line, &std, &r.CreatedAt, &r.UpdatedAt); err != nil {
			return nil, err
		}
		r.IsStdlib = std != 0
		out = append(out, r)
	}
	return out, rows.Err()
}

// UpsertSymbolsBatch writes records in one transaction. It deliberately does not
// report the assigned ids: every caller needs the ids of symbols beyond this
// batch and loads them with LoadSymbolMap anyway, so returning them here only
// bought a per-record index lookup that was thrown away.
func (s *Store) UpsertSymbolsBatch(records []SymbolRecord) error {
	if len(records) == 0 {
		return nil
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()

	stmt, err := tx.Prepare(`
		INSERT INTO symbol_index (directory, language, package, name, qualified_name, kind, file_path, line, end_line,
			signature, doc, start_byte, end_byte, created_at, updated_at, visibility, flags, type_ref, source)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(directory, qualified_name) DO UPDATE SET
			language = excluded.language,
			package = excluded.package,
			name = excluded.name,
			kind = excluded.kind,
			file_path = excluded.file_path,
			line = excluded.line,
			end_line = excluded.end_line,
			signature = excluded.signature,
			doc = excluded.doc,
			start_byte = excluded.start_byte,
			end_byte = excluded.end_byte,
			updated_at = excluded.updated_at,
			visibility = excluded.visibility,
			flags = excluded.flags,
			type_ref = excluded.type_ref,
			source = excluded.source`)
	if err != nil {
		return err
	}
	defer stmt.Close()

	now := time.Now().UnixMilli()
	for _, r := range records {
		if r.QualifiedName == "" {
			r.QualifiedName = QualifiedName(r.Package, r.Name)
		}
		if r.CreatedAt == 0 {
			r.CreatedAt = now
		}
		if _, err := stmt.Exec(r.Directory, r.Language, r.Package, r.Name, r.QualifiedName, string(r.Kind),
			r.FilePath, r.Line, r.EndLine, r.Signature, r.Doc, r.StartByte, r.EndByte, r.CreatedAt, now,
			r.Visibility, int(r.Flags), r.TypeRef, sourceOrDefault(r.Source)); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *Store) UpsertImportsBatch(records []ImportRecord) error {
	if len(records) == 0 {
		return nil
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	stmt, err := tx.Prepare(`
		INSERT INTO import_index (directory, file_path, import_path, alias, line, is_stdlib, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?)`)
	if err != nil {
		return err
	}
	defer stmt.Close()
	now := time.Now().UnixMilli()
	for _, r := range records {
		std := 0
		if r.IsStdlib {
			std = 1
		}
		if _, err := stmt.Exec(r.Directory, r.FilePath, r.ImportPath, r.Alias, r.Line, std, now, now); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *Store) UpsertCallsBatch(records []CallRecord) error {
	if len(records) == 0 {
		return nil
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	stmt, err := tx.Prepare(`
		INSERT INTO call_index (directory, caller_symbol_id, callee_symbol_id, call_type, file_path, line, start_byte, end_byte, created_at, roles, source)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT(directory, caller_symbol_id, callee_symbol_id, call_type, file_path, line) DO NOTHING`)
	if err != nil {
		return err
	}
	defer stmt.Close()
	now := time.Now().UnixMilli()
	for _, r := range records {
		if _, err := stmt.Exec(r.Directory, r.CallerSymbolID, r.CalleeSymbolID, string(r.CallType),
			r.FilePath, r.Line, r.StartByte, r.EndByte, now, int(r.Roles), sourceOrDefault(r.Source)); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func scanSymbol(row *sql.Row) (*SymbolRecord, error) {
	var r SymbolRecord
	var kind string
	if err := row.Scan(&r.ID, &r.Directory, &r.Language, &r.Package, &r.Name, &r.QualifiedName, &kind,
		&r.FilePath, &r.Line, &r.EndLine, &r.Signature, &r.Doc, &r.StartByte, &r.EndByte, &r.CreatedAt, &r.UpdatedAt); err != nil {
		return nil, err
	}
	r.Kind = callgraph.NodeKind(kind)
	return &r, nil
}

func scanSymbolRows(rows *sql.Rows) (*SymbolRecord, error) {
	var r SymbolRecord
	var kind string
	if err := rows.Scan(&r.ID, &r.Directory, &r.Language, &r.Package, &r.Name, &r.QualifiedName, &kind,
		&r.FilePath, &r.Line, &r.EndLine, &r.Signature, &r.Doc, &r.StartByte, &r.EndByte, &r.CreatedAt, &r.UpdatedAt); err != nil {
		return nil, err
	}
	r.Kind = callgraph.NodeKind(kind)
	return &r, nil
}

func scanCallJoinRows(rows *sql.Rows) ([]CallRecord, []SymbolRecord, error) {
	var calls []CallRecord
	var syms []SymbolRecord
	for rows.Next() {
		var c CallRecord
		var ct string
		var s SymbolRecord
		var kind string
		if err := rows.Scan(
			&c.ID, &c.Directory, &c.CallerSymbolID, &c.CalleeSymbolID, &ct, &c.FilePath, &c.Line, &c.StartByte, &c.EndByte, &c.CreatedAt,
			&s.ID, &s.Directory, &s.Language, &s.Package, &s.Name, &s.QualifiedName, &kind, &s.FilePath,
			&s.Line, &s.EndLine, &s.Signature, &s.Doc, &s.StartByte, &s.EndByte, &s.CreatedAt, &s.UpdatedAt,
		); err != nil {
			return nil, nil, err
		}
		c.CallType = callgraph.CallType(ct)
		s.Kind = callgraph.NodeKind(kind)
		calls = append(calls, c)
		syms = append(syms, s)
	}
	return calls, syms, rows.Err()
}
