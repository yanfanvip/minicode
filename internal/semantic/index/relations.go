package semindex

import (
	"fmt"
	"strings"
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

// DegreeSymbol is a symbol with its combined in+out degree.
type DegreeSymbol struct {
	SymbolRecord
	Degree int
}

// TopDegreeSymbols returns the most-connected symbols (highest call edge count).
func (s *Store) TopDegreeSymbols(directory string, limit int) ([]DegreeSymbol, error) {
	if limit <= 0 {
		limit = 5
	}
	rows, err := s.db.Query(`
		SELECT s.id, s.directory, s.language, s.package, s.name, s.qualified_name, s.kind, s.file_path,
		       s.line, s.end_line, s.signature, s.doc, s.start_byte, s.end_byte, s.created_at, s.updated_at,
		       (SELECT COUNT(*) FROM call_index c
		         WHERE c.caller_symbol_id = s.id OR c.callee_symbol_id = s.id) AS degree
		FROM symbol_index s
		WHERE s.directory = ?
		ORDER BY degree DESC, s.package, s.name
		LIMIT ?`, directory, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []DegreeSymbol
	for rows.Next() {
		var d DegreeSymbol
		var kind string
		if err := rows.Scan(&d.ID, &d.Directory, &d.Language, &d.Package, &d.Name, &d.QualifiedName, &kind,
			&d.FilePath, &d.Line, &d.EndLine, &d.Signature, &d.Doc, &d.StartByte, &d.EndByte,
			&d.CreatedAt, &d.UpdatedAt, &d.Degree); err != nil {
			return nil, err
		}
		d.Kind = callgraph.NodeKind(kind)
		out = append(out, d)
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

// ReachableSymbol is a symbol reached from a root, with the hop count that got
// there. Depth turns a flat list into an actual chain the caller can read.
type ReachableSymbol struct {
	SymbolRecord
	Depth int
}

// ReachableSymbolWithEdges is a reachable symbol together with the edge that
// first reached it (zero values for the root symbol).
type ReachableSymbolWithEdges struct {
	SymbolRecord
	Depth       int
	ViaCallerID int64
	ViaCallType callgraph.CallType
}

// ReachableFrom walks call edges outward from symbolID, breadth first.
func (s *Store) ReachableFrom(directory string, symbolID int64, maxDepth int) ([]ReachableSymbol, error) {
	recs, err := s.ReachableFromWithEdges(directory, symbolID, maxDepth)
	if err != nil {
		return nil, err
	}
	out := make([]ReachableSymbol, len(recs))
	for i, r := range recs {
		out[i] = ReachableSymbol{SymbolRecord: r.SymbolRecord, Depth: r.Depth}
	}
	return out, nil
}

// ReachableFromWithEdges walks call edges outward and returns both the symbols
// reached and the edge (caller + call type) that first reached each one.
// D3: merges calleeIDs + symbolsByIDs into a single JOIN per BFS layer.
func (s *Store) ReachableFromWithEdges(directory string, symbolID int64, maxDepth int) ([]ReachableSymbolWithEdges, error) {
	if maxDepth <= 0 {
		maxDepth = 5
	}
	visited := map[int64]struct{}{symbolID: {}}
	frontier := []int64{symbolID}
	var out []ReachableSymbolWithEdges

	for depth := 1; depth <= maxDepth && len(frontier) > 0; depth++ {
		// D3: single JOIN query to get callee symbols and edge info at once.
		nextRecs, err := s.calleeIDsWithEdges(directory, frontier)
		if err != nil {
			return nil, err
		}
		var fresh []ReachableSymbolWithEdges
		for _, nr := range nextRecs {
			if _, seen := visited[nr.SymbolRecord.ID]; seen {
				continue
			}
			visited[nr.SymbolRecord.ID] = struct{}{}
			nr.Depth = depth
			fresh = append(fresh, nr)
		}
		if len(fresh) == 0 {
			break
		}
		out = append(out, fresh...)
		newFrontier := make([]int64, len(fresh))
		for i, f := range fresh {
			newFrontier[i] = f.SymbolRecord.ID
		}
		frontier = newFrontier
	}
	return out, nil
}

// calleeIDsWithEdges returns callee symbols together with the edge that
// reached them, for one BFS hop. D3: replaces two separate queries (calleeIDs
// + symbolsByIDs) with a single JOIN.
func (s *Store) calleeIDsWithEdges(directory string, from []int64) ([]ReachableSymbolWithEdges, error) {
	if len(from) == 0 {
		return nil, nil
	}
	var out []ReachableSymbolWithEdges
	for start := 0; start < len(from); start += sqlChunk {
		end := start + sqlChunk
		if end > len(from) {
			end = len(from)
		}
		chunk := from[start:end]
		placeholders := strings.TrimSuffix(strings.Repeat("?,", len(chunk)), ",")
		args := make([]any, 0, len(chunk)*2+2)
		args = append(args, directory)
		for _, id := range chunk {
			args = append(args, id)
		}
		args = append(args, directory)
		for _, id := range chunk {
			args = append(args, id)
		}
		rows, err := s.db.Query(`
			SELECT s.id, s.directory, s.language, s.package, s.name, s.qualified_name, s.kind, s.file_path,
			       s.line, s.end_line, s.signature, s.doc, s.start_byte, s.end_byte, s.created_at, s.updated_at,
			       c.caller_symbol_id, c.call_type
			FROM call_index c
			JOIN symbol_index s ON s.id = c.callee_symbol_id
			WHERE c.directory = ? AND c.caller_symbol_id IN (`+placeholders+`)
			UNION ALL
			SELECT s.id, s.directory, s.language, s.package, s.name, s.qualified_name, s.kind, s.file_path,
			       s.line, s.end_line, s.signature, s.doc, s.start_byte, s.end_byte, s.created_at, s.updated_at,
			       r.from_symbol_id, 'implementation'
			FROM symbol_relation r
			JOIN symbol_index s ON s.id = r.from_symbol_id
			WHERE r.directory = ? AND r.kind = 'implementation' AND r.to_symbol_id IN (`+placeholders+`)`, args...)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var rec ReachableSymbolWithEdges
			var kind, ct string
			if err := rows.Scan(
				&rec.ID, &rec.Directory, &rec.Language, &rec.Package, &rec.Name, &rec.QualifiedName, &kind,
				&rec.FilePath, &rec.Line, &rec.EndLine, &rec.Signature, &rec.Doc, &rec.StartByte, &rec.EndByte,
				&rec.CreatedAt, &rec.UpdatedAt, &rec.ViaCallerID, &ct,
			); err != nil {
				rows.Close()
				return nil, err
			}
			rec.Kind = callgraph.NodeKind(kind)
			rec.ViaCallType = callgraph.CallType(ct)
			out = append(out, rec)
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return nil, err
		}
		rows.Close()
	}
	return out, nil
}

// calleeIDs returns everything one hop out from the given symbols.
func (s *Store) calleeIDs(directory string, from []int64) ([]int64, error) {
	if len(from) == 0 {
		return nil, nil
	}
	var out []int64
	for start := 0; start < len(from); start += sqlChunk {
		end := start + sqlChunk
		if end > len(from) {
			end = len(from)
		}
		chunk := from[start:end]
		placeholders := strings.TrimSuffix(strings.Repeat("?,", len(chunk)), ",")
		args := make([]any, 0, len(chunk)*2+2)
		args = append(args, directory)
		for _, id := range chunk {
			args = append(args, id)
		}
		args = append(args, directory)
		for _, id := range chunk {
			args = append(args, id)
		}
		rows, err := s.db.Query(`
			SELECT callee_symbol_id FROM call_index
			WHERE directory = ? AND caller_symbol_id IN (`+placeholders+`)
			UNION
			SELECT from_symbol_id FROM symbol_relation
			WHERE directory = ? AND kind = 'implementation' AND to_symbol_id IN (`+placeholders+`)`, args...)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			var id int64
			if err := rows.Scan(&id); err != nil {
				rows.Close()
				return nil, err
			}
			out = append(out, id)
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return nil, err
		}
		rows.Close()
	}
	return out, nil
}

func (s *Store) symbolsByIDs(ids []int64) ([]SymbolRecord, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	var out []SymbolRecord
	for start := 0; start < len(ids); start += sqlChunk {
		end := start + sqlChunk
		if end > len(ids) {
			end = len(ids)
		}
		chunk := ids[start:end]
		placeholders := strings.TrimSuffix(strings.Repeat("?,", len(chunk)), ",")
		args := make([]any, 0, len(chunk))
		for _, id := range chunk {
			args = append(args, id)
		}
		rows, err := s.db.Query(`
			SELECT id, directory, language, package, name, qualified_name, kind, file_path,
			       line, end_line, signature, doc, start_byte, end_byte, created_at, updated_at
			FROM symbol_index WHERE id IN (`+placeholders+`) ORDER BY package, name`, args...)
		if err != nil {
			return nil, err
		}
		for rows.Next() {
			rec, err := scanSymbolRows(rows)
			if err != nil {
				rows.Close()
				return nil, err
			}
			out = append(out, *rec)
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return nil, err
		}
		rows.Close()
	}
	return out, nil
}

// StdlibImportPaths returns the import paths classified as standard library.
func (s *Store) StdlibImportPaths(directory string) (map[string]struct{}, error) {
	rows, err := s.db.Query(`
		SELECT DISTINCT import_path FROM import_index
		WHERE directory = ? AND is_stdlib = 1`, directory)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]struct{}{}
	for rows.Next() {
		var p string
		if err := rows.Scan(&p); err != nil {
			return nil, err
		}
		out[p] = struct{}{}
	}
	return out, rows.Err()
}

// AccessOccurrence is one read or write of a symbol.
type AccessOccurrence struct {
	Caller   SymbolRecord
	FilePath string
	Line     int
	Write    bool
	FromTest bool
}

// AccessesOf lists reads and writes of a symbol, using the SCIP role bits.
func (s *Store) AccessesOf(symbolID int64, writesOnly bool, limit int) ([]AccessOccurrence, error) {
	if limit <= 0 {
		limit = 100
	}
	q := `
		SELECT c.file_path, c.line, c.roles,
		       s.id, s.directory, s.language, s.package, s.name, s.qualified_name, s.kind, s.file_path,
		       s.line, s.end_line, s.signature, s.doc, s.start_byte, s.end_byte, s.created_at, s.updated_at
		FROM call_index c JOIN symbol_index s ON s.id = c.caller_symbol_id
		WHERE c.callee_symbol_id = ?`
	args := []any{symbolID}
	if writesOnly {
		q += ` AND c.roles & ? != 0`
		args = append(args, int(RoleWriteAccess))
	}
	q += ` ORDER BY c.file_path, c.line LIMIT ?`
	args = append(args, limit)

	rows, err := s.db.Query(q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []AccessOccurrence
	for rows.Next() {
		var occ AccessOccurrence
		var roles int
		var kind string
		var r SymbolRecord
		if err := rows.Scan(&occ.FilePath, &occ.Line, &roles,
			&r.ID, &r.Directory, &r.Language, &r.Package, &r.Name, &r.QualifiedName, &kind, &r.FilePath,
			&r.Line, &r.EndLine, &r.Signature, &r.Doc, &r.StartByte, &r.EndByte, &r.CreatedAt, &r.UpdatedAt); err != nil {
			return nil, err
		}
		r.Kind = callgraph.NodeKind(kind)
		occ.Caller = r
		occ.Write = SymbolRole(roles).Has(RoleWriteAccess)
		occ.FromTest = SymbolRole(roles).Has(RoleTest)
		out = append(out, occ)
	}
	return out, rows.Err()
}

// InterfaceInfo describes an interface symbol and its declared methods.
type InterfaceInfo struct {
	Package string
	Name    string
	Methods []string
}

// ListInterfacesByDirectory returns all interface symbols in a directory with
// their method names. This is used by reachability annotation to avoid holding
// the full extracted FileSymbols in memory.
func (s *Store) ListInterfacesByDirectory(directory string) ([]InterfaceInfo, error) {
	// Step 1: Find all interface symbols.
	ifaceRows, err := s.db.Query(`
		SELECT package, name FROM symbol_index
		WHERE directory = ? AND kind = 'interface'`, directory)
	if err != nil {
		return nil, fmt.Errorf("query interfaces: %w", err)
	}
	defer ifaceRows.Close()

	type ifaceInfo struct {
		pkg  string
		name string
	}
	var ifaces []ifaceInfo
	for ifaceRows.Next() {
		var pkg, name string
		if err := ifaceRows.Scan(&pkg, &name); err != nil {
			return nil, err
		}
		ifaces = append(ifaces, ifaceInfo{pkg: pkg, name: name})
	}
	if err := ifaceRows.Err(); err != nil {
		return nil, err
	}

	if len(ifaces) == 0 {
		return nil, nil
	}

	// Step 2: For each interface, find methods named "TypeName.MethodName".
	var out []InterfaceInfo
	for _, iface := range ifaces {
		prefix := iface.name + "."
		methodRows, err := s.db.Query(`
			SELECT name FROM symbol_index
			WHERE directory = ? AND package = ? AND kind = 'method' AND name LIKE ?`, directory, iface.pkg, prefix+"%")
		if err != nil {
			return nil, fmt.Errorf("query interface methods: %w", err)
		}
		var methods []string
		for methodRows.Next() {
			var name string
			if err := methodRows.Scan(&name); err != nil {
				methodRows.Close()
				return nil, err
			}
			// Strip the "TypeName." prefix to get just the method name.
			if len(name) > len(prefix) {
				methods = append(methods, name[len(prefix):])
			}
		}
		methodRows.Close()
		if err := methodRows.Err(); err != nil {
			return nil, err
		}
		out = append(out, InterfaceInfo{
			Package: iface.pkg,
			Name:    iface.name,
			Methods: methods,
		})
	}
	return out, nil
}
