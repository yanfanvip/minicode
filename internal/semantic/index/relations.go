package semindex

import (
	"time"

	"github.com/prasenjeet-symon/minicode/internal/callgraph"
)

// UpsertRelationsBatch stores SCIP-style relationships between symbols.
func (s *Store) UpsertRelationsBatch(records []SymbolRelation) error {
	if len(records) == 0 {
		return nil
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	stmt, err := tx.Prepare(`
		INSERT INTO symbol_relation (directory, from_symbol_id, to_symbol_id, kind, created_at)
		VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(directory, from_symbol_id, to_symbol_id, kind) DO NOTHING`)
	if err != nil {
		return err
	}
	defer stmt.Close()
	now := time.Now().UnixMilli()
	for _, r := range records {
		if r.FromID == 0 || r.ToID == 0 || r.FromID == r.ToID {
			continue
		}
		if r.Kind == "" {
			r.Kind = RelationImplementation
		}
		if _, err := stmt.Exec(r.Directory, r.FromID, r.ToID, r.Kind, now); err != nil {
			return err
		}
	}
	return tx.Commit()
}

func (s *Store) DeleteRelationsByDirectory(directory string) error {
	_, err := s.db.Exec(`DELETE FROM symbol_relation WHERE directory = ?`, directory)
	return err
}

// ListRelations returns relationships of a kind for a workspace.
func (s *Store) ListRelations(directory, kind string) ([]SymbolRelation, error) {
	q := `SELECT id, directory, from_symbol_id, to_symbol_id, kind, created_at
	      FROM symbol_relation WHERE directory = ?`
	args := []any{directory}
	if kind != "" {
		q += ` AND kind = ?`
		args = append(args, kind)
	}
	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []SymbolRelation
	for rows.Next() {
		var r SymbolRelation
		if err := rows.Scan(&r.ID, &r.Directory, &r.FromID, &r.ToID, &r.Kind, &r.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// AddSymbolFlags ORs extra flag bits onto the given symbols, so several passes
// can each contribute what they discovered without clobbering each other.
func (s *Store) AddSymbolFlags(ids []int64, flags SymbolFlags) error {
	if len(ids) == 0 || flags == 0 {
		return nil
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	stmt, err := tx.Prepare(`UPDATE symbol_index SET flags = flags | ? WHERE id = ?`)
	if err != nil {
		return err
	}
	defer stmt.Close()
	for _, id := range ids {
		if _, err := stmt.Exec(int(flags), id); err != nil {
			return err
		}
	}
	return tx.Commit()
}

// DeadCodeCandidate is a symbol with no discoverable references, together with
// everything known about why the finding might be wrong.
type DeadCodeCandidate struct {
	Symbol SymbolRecord
	// Confidence is "low", "medium" or "high"; it is never certainty.
	Confidence string
	// Caveats lists the reasons this may be a false positive.
	Caveats []string
}

// UnreferencedSymbols returns callable symbols that no call or use edge reaches
// and that no relationship marks as an interface implementation.
//
// This is deliberately named "unreferenced" rather than "dead": the call graph is
// built from syntax and name binding, not types, so it cannot see reflection,
// dynamic dispatch it failed to match, code generation, or consumers outside the
// workspace. Callers must present the result as candidates.
func (s *Store) UnreferencedSymbols(directory string, kinds []string, limit int) ([]SymbolRecord, error) {
	if limit <= 0 {
		limit = 100
	}
	// visibility and flags are selected explicitly: confidence grading depends on
	// them and the shared symbol scanner does not read them.
	q := `
		SELECT s.id, s.directory, s.language, s.package, s.name, s.qualified_name, s.kind, s.file_path,
		       s.line, s.end_line, s.signature, s.doc, s.start_byte, s.end_byte, s.created_at, s.updated_at,
		       s.visibility, s.flags
		FROM symbol_index s
		WHERE s.directory = ?
		  AND NOT EXISTS (SELECT 1 FROM call_index c WHERE c.callee_symbol_id = s.id)
		  AND NOT EXISTS (SELECT 1 FROM symbol_relation r WHERE r.to_symbol_id = s.id OR r.from_symbol_id = s.id)
		  AND s.flags = 0`
	args := []any{directory}
	if len(kinds) > 0 {
		q += ` AND s.kind IN (`
		for i, k := range kinds {
			if i > 0 {
				q += `,`
			}
			q += `?`
			args = append(args, k)
		}
		q += `)`
	}
	q += ` ORDER BY s.file_path, s.line LIMIT ?`
	args = append(args, limit)

	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []SymbolRecord
	for rows.Next() {
		var r SymbolRecord
		var kind string
		var flags int
		if err := rows.Scan(&r.ID, &r.Directory, &r.Language, &r.Package, &r.Name, &r.QualifiedName, &kind,
			&r.FilePath, &r.Line, &r.EndLine, &r.Signature, &r.Doc, &r.StartByte, &r.EndByte,
			&r.CreatedAt, &r.UpdatedAt, &r.Visibility, &flags); err != nil {
			return nil, err
		}
		r.Kind = callgraph.NodeKind(kind)
		r.Flags = SymbolFlags(flags)
		out = append(out, r)
	}
	return out, rows.Err()
}

// AddressTakenSymbolIDs returns callable symbols that are referenced without
// being called. Such a symbol may be invoked through the reference later, so it
// cannot be reported unreachable.
func (s *Store) AddressTakenSymbolIDs(directory string) ([]int64, error) {
	rows, err := s.db.Query(`
		SELECT DISTINCT c.callee_symbol_id
		FROM call_index c
		JOIN symbol_index s ON s.id = c.callee_symbol_id
		WHERE c.directory = ? AND c.call_type <> 'direct'
		  AND s.kind IN ('function','method','constructor')`, directory)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, err
		}
		out = append(out, id)
	}
	return out, rows.Err()
}

// ImplementationsOf returns the symbols recorded as implementing the given
// symbol, and the symbols it implements.
func (s *Store) ImplementationsOf(symbolID int64) (implementers, implemented []SymbolRecord, err error) {
	load := func(q string) ([]SymbolRecord, error) {
		rows, qerr := s.db.Query(q, symbolID)
		if qerr != nil {
			return nil, qerr
		}
		defer rows.Close()
		var out []SymbolRecord
		for rows.Next() {
			rec, serr := scanSymbolRows(rows)
			if serr != nil {
				return nil, serr
			}
			out = append(out, *rec)
		}
		return out, rows.Err()
	}
	const cols = `s.id, s.directory, s.language, s.package, s.name, s.qualified_name, s.kind, s.file_path,
	              s.line, s.end_line, s.signature, s.doc, s.start_byte, s.end_byte, s.created_at, s.updated_at`
	implementers, err = load(`SELECT ` + cols + ` FROM symbol_relation r JOIN symbol_index s ON s.id = r.from_symbol_id
	                          WHERE r.to_symbol_id = ? AND r.kind = 'implementation'`)
	if err != nil {
		return nil, nil, err
	}
	implemented, err = load(`SELECT ` + cols + ` FROM symbol_relation r JOIN symbol_index s ON s.id = r.to_symbol_id
	                         WHERE r.from_symbol_id = ? AND r.kind = 'implementation'`)
	if err != nil {
		return nil, nil, err
	}
	return implementers, implemented, nil
}

// ReachabilityExclusionCounts reports how many symbols were withheld from an
// unreferenced report and why, so the size of the blind spot is visible.
func (s *Store) ReachabilityExclusionCounts(directory string) (map[string]int, error) {
	out := map[string]int{}
	for label, flag := range map[string]SymbolFlags{
		"address_taken":    FlagAddressTaken,
		"entry_point":      FlagEntryPoint,
		"interface_method": FlagInterfaceMethod,
		"test_symbol":      FlagTestSymbol,
	} {
		var n int
		if err := s.db.QueryRow(
			`SELECT COUNT(*) FROM symbol_index WHERE directory = ? AND flags & ? != 0`,
			directory, int(flag)).Scan(&n); err != nil {
			return nil, err
		}
		if n > 0 {
			out[label] = n
		}
	}
	return out, nil
}

// ReferencesWithRoles returns each reference to a symbol together with its SCIP
// role bits and whether it came from test code.
type ReferenceOccurrence struct {
	Caller   SymbolRecord
	CallType callgraph.CallType
	FilePath string
	Line     int
	Roles    SymbolRole
}

// ReferencesTo lists every occurrence that reaches symbolID.
func (s *Store) ReferencesTo(symbolID int64, limit int) ([]ReferenceOccurrence, error) {
	if limit <= 0 {
		limit = 100
	}
	rows, err := s.db.Query(`
		SELECT c.call_type, c.file_path, c.line, c.roles,
		       s.id, s.directory, s.language, s.package, s.name, s.qualified_name, s.kind, s.file_path,
		       s.line, s.end_line, s.signature, s.doc, s.start_byte, s.end_byte, s.created_at, s.updated_at
		FROM call_index c JOIN symbol_index s ON s.id = c.caller_symbol_id
		WHERE c.callee_symbol_id = ?
		ORDER BY c.file_path, c.line LIMIT ?`, symbolID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ReferenceOccurrence
	for rows.Next() {
		var occ ReferenceOccurrence
		var callType, kind string
		var roles int
		var r SymbolRecord
		if err := rows.Scan(&callType, &occ.FilePath, &occ.Line, &roles,
			&r.ID, &r.Directory, &r.Language, &r.Package, &r.Name, &r.QualifiedName, &kind, &r.FilePath,
			&r.Line, &r.EndLine, &r.Signature, &r.Doc, &r.StartByte, &r.EndByte, &r.CreatedAt, &r.UpdatedAt); err != nil {
			return nil, err
		}
		r.Kind = callgraph.NodeKind(kind)
		occ.Caller = r
		occ.CallType = callgraph.CallType(callType)
		occ.Roles = SymbolRole(roles)
		out = append(out, occ)
	}
	return out, rows.Err()
}

// LoadPackageImports maps each package to the import paths used anywhere in it.
// Import scope is a package-level property in Go: a struct field declared in one
// file is used in another, so resolving a member call needs the whole package's
// import surface, not just the current file's.
func (s *Store) LoadPackageImports(directory string) (map[string][]string, error) {
	rows, err := s.db.Query(`
		SELECT DISTINCT sym.package, imp.import_path
		FROM import_index imp
		JOIN symbol_index sym ON sym.directory = imp.directory AND sym.file_path = imp.file_path
		WHERE imp.directory = ?`, directory)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string][]string{}
	seen := map[string]struct{}{}
	for rows.Next() {
		var pkg, path string
		if err := rows.Scan(&pkg, &path); err != nil {
			return nil, err
		}
		if pkg == "" || path == "" {
			continue
		}
		k := pkg + "\x00" + path
		if _, dup := seen[k]; dup {
			continue
		}
		seen[k] = struct{}{}
		out[pkg] = append(out[pkg], path)
	}
	return out, rows.Err()
}

// GraphSymbol is a node for the graph explorer, carrying the analysis dimensions
// the visualisation encodes.
type GraphSymbol struct {
	SymbolRecord
	// Degree is how many call edges touch this symbol. It ranks which symbols are
	// worth showing when the graph is capped.
	Degree int
}

// ListGraphSymbols returns the most connected symbols first, so a capped graph
// shows the structurally important ones rather than an arbitrary slice.
func (s *Store) ListGraphSymbols(directory, pkg, kind string, limit int, includeTests bool) ([]GraphSymbol, error) {
	if limit <= 0 {
		limit = 300
	}
	q := `
		SELECT s.id, s.directory, s.language, s.package, s.name, s.qualified_name, s.kind, s.file_path,
		       s.line, s.end_line, s.signature, s.doc, s.start_byte, s.end_byte, s.created_at, s.updated_at,
		       s.visibility, s.flags,
		       (SELECT COUNT(*) FROM call_index c
		         WHERE c.caller_symbol_id = s.id OR c.callee_symbol_id = s.id) AS degree
		FROM symbol_index s
		WHERE s.directory = ?`
	args := []any{directory}
	if pkg != "" {
		q += ` AND s.package = ?`
		args = append(args, pkg)
	}
	if kind != "" {
		q += ` AND s.kind = ?`
		args = append(args, kind)
	}
	if !includeTests {
		q += ` AND s.flags & ? = 0`
		args = append(args, int(FlagTestSymbol))
	}
	q += ` ORDER BY degree DESC, s.package, s.name LIMIT ?`
	args = append(args, limit)

	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []GraphSymbol
	for rows.Next() {
		var g GraphSymbol
		var kindStr string
		var flags int
		if err := rows.Scan(&g.ID, &g.Directory, &g.Language, &g.Package, &g.Name, &g.QualifiedName, &kindStr,
			&g.FilePath, &g.Line, &g.EndLine, &g.Signature, &g.Doc, &g.StartByte, &g.EndByte,
			&g.CreatedAt, &g.UpdatedAt, &g.Visibility, &flags, &g.Degree); err != nil {
			return nil, err
		}
		g.Kind = callgraph.NodeKind(kindStr)
		g.Flags = SymbolFlags(flags)
		out = append(out, g)
	}
	return out, rows.Err()
}

// GraphEdge is a relationship between two displayed symbols.
type GraphEdge struct {
	CallerID int64
	CalleeID int64
	Kind     string
	Roles    SymbolRole
}

// InducedEdges returns call edges and implementation relations whose endpoints are
// both in ids, so the graph never references a node it is not drawing.
func (s *Store) InducedEdges(directory string, ids []int64) ([]GraphEdge, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	inSet := make(map[int64]struct{}, len(ids))
	for _, id := range ids {
		inSet[id] = struct{}{}
	}
	var out []GraphEdge

	collect := func(q string, kindCol bool) error {
		rows, err := s.db.Query(q, directory)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var e GraphEdge
			var roles int
			if kindCol {
				if err := rows.Scan(&e.CallerID, &e.CalleeID, &e.Kind, &roles); err != nil {
					return err
				}
				e.Roles = SymbolRole(roles)
			} else {
				if err := rows.Scan(&e.CallerID, &e.CalleeID); err != nil {
					return err
				}
				e.Kind = RelationImplementation
			}
			if _, ok := inSet[e.CallerID]; !ok {
				continue
			}
			if _, ok := inSet[e.CalleeID]; !ok {
				continue
			}
			out = append(out, e)
		}
		return rows.Err()
	}

	if err := collect(`SELECT caller_symbol_id, callee_symbol_id, call_type, roles
	                   FROM call_index WHERE directory = ?`, true); err != nil {
		return nil, err
	}
	if err := collect(`SELECT from_symbol_id, to_symbol_id
	                   FROM symbol_relation WHERE directory = ? AND kind = 'implementation'`, false); err != nil {
		return nil, err
	}
	return out, nil
}
