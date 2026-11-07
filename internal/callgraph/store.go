package callgraph

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/prasenjeet-symon/minicode/internal/db"
)

// Store provides persistence operations for call graph nodes and edges.
type Store struct {
	db *db.DB
}

// NewStore creates a new Store backed by the given database.
func NewStore(database *db.DB) *Store {
	return &Store{db: database}
}

// ──── Node CRUD ────

// upsertNodeSQL is shared by the single and batch upserts.
//
// RETURNING is what makes the id correct. LastInsertId() only reports a row that
// was actually inserted, so on the ON CONFLICT branch it returned whatever row
// happened to be inserted last — a different node's id, silently attaching that
// node's edges to this symbol on every rebuild.
const upsertNodeSQL = `
	INSERT INTO call_node (directory, package, symbol, file_path, line, end_line, kind, signature, doc, created_at, updated_at)
	VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	ON CONFLICT(directory, package, symbol) DO UPDATE SET
		file_path = excluded.file_path,
		line = excluded.line,
		end_line = excluded.end_line,
		kind = excluded.kind,
		signature = excluded.signature,
		doc = excluded.doc,
		updated_at = excluded.updated_at
	RETURNING id`

func upsertNodeArgs(n CallNode, now int64) []any {
	return []any{n.Directory, n.Package, n.Symbol, n.FilePath, n.Line, n.EndLine,
		string(n.Kind), n.Signature, n.Doc, now, now}
}

// UpsertNode inserts a call node or updates it if one with the same
// (directory, package, symbol) already exists. Returns the node with its ID set.
func (s *Store) UpsertNode(n CallNode) (*CallNode, error) {
	now := time.Now().UnixMilli()
	var id int64
	if err := s.db.QueryRow(upsertNodeSQL, upsertNodeArgs(n, now)...).Scan(&id); err != nil {
		return nil, fmt.Errorf("upsert call node: %w", err)
	}
	n.ID = id
	n.UpdatedAt = now
	if n.CreatedAt == 0 {
		n.CreatedAt = now
	}
	return &n, nil
}

// UpsertNodesBatch upserts nodes in a single transaction and returns their ids
// positionally. One statement per node is unavoidable — each needs its id back —
// but one commit for the whole batch is not: outside a transaction every row was
// its own commit, and under WAL that meant a log write per symbol.
func (s *Store) UpsertNodesBatch(nodes []CallNode) ([]int64, error) {
	if len(nodes) == 0 {
		return nil, nil
	}
	tx, err := s.db.BeginTx(context.Background(), nil)
	if err != nil {
		return nil, fmt.Errorf("begin tx: %w", err)
	}
	defer tx.Rollback()

	stmt, err := tx.Prepare(upsertNodeSQL)
	if err != nil {
		return nil, fmt.Errorf("prepare node upsert: %w", err)
	}
	defer stmt.Close()

	now := time.Now().UnixMilli()
	ids := make([]int64, len(nodes))
	for i, n := range nodes {
		if err := stmt.QueryRow(upsertNodeArgs(n, now)...).Scan(&ids[i]); err != nil {
			return nil, fmt.Errorf("upsert call node %s.%s: %w", n.Package, n.Symbol, err)
		}
	}
	if err := tx.Commit(); err != nil {
		return nil, err
	}
	return ids, nil
}

// GetNode retrieves a call node by its row ID.
func (s *Store) GetNode(id int64) (*CallNode, error) {
	row := s.db.QueryRow(`
		SELECT id, directory, package, symbol, file_path, line, end_line, kind, signature, doc, created_at, updated_at
		FROM call_node WHERE id = ?
	`, id)
	return scanNode(row)
}

// GetNodeBySymbol retrieves a call node by directory + package + symbol.
func (s *Store) GetNodeBySymbol(directory, pkg, symbol string) (*CallNode, error) {
	row := s.db.QueryRow(`
		SELECT id, directory, package, symbol, file_path, line, end_line, kind, signature, doc, created_at, updated_at
		FROM call_node WHERE directory = ? AND package = ? AND symbol = ?
	`, directory, pkg, symbol)
	return scanNode(row)
}

// ListNodesByDirectory returns all call nodes for a directory, optionally filtered by package or kind.
func (s *Store) ListNodesByDirectory(directory string, pkgFilter string, kindFilter NodeKind) ([]CallNode, error) {
	query := `SELECT id, directory, package, symbol, file_path, line, end_line, kind, signature, doc, created_at, updated_at
			  FROM call_node WHERE directory = ?`
	args := []any{directory}
	if pkgFilter != "" {
		query += ` AND package = ?`
		args = append(args, pkgFilter)
	}
	if kindFilter != "" {
		query += ` AND kind = ?`
		args = append(args, string(kindFilter))
	}
	query += ` ORDER BY package, symbol`

	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, fmt.Errorf("list call nodes: %w", err)
	}
	defer rows.Close()

	var nodes []CallNode
	for rows.Next() {
		n, err := scanNodeRows(rows)
		if err != nil {
			return nil, err
		}
		nodes = append(nodes, *n)
	}
	return nodes, rows.Err()
}

// ListKeyNodesByDirectory returns the highest-degree call nodes for a directory.
// Degree is the sum of incoming and outgoing edges, making highly connected
// symbols more useful for an initial graph overview than alphabetical order.
func (s *Store) ListKeyNodesByDirectory(directory string, pkgFilter string, kindFilter NodeKind, limit int) ([]CallNode, error) {
	if limit <= 0 {
		return s.ListNodesByDirectory(directory, pkgFilter, kindFilter)
	}

	query := `
		WITH degree AS (
			SELECT n.id, COUNT(e.id) AS degree
			FROM call_node n
			LEFT JOIN call_edge e
			  ON e.directory = n.directory
			 AND (e.caller_id = n.id OR e.callee_id = n.id)
			WHERE n.directory = ?`
	args := []any{directory}
	if pkgFilter != "" {
		query += ` AND n.package = ?`
		args = append(args, pkgFilter)
	}
	if kindFilter != "" {
		query += ` AND n.kind = ?`
		args = append(args, string(kindFilter))
	}
	query += `
			GROUP BY n.id
		)
		SELECT n.id, n.directory, n.package, n.symbol, n.file_path, n.line, n.end_line, n.kind, n.signature, n.doc, n.created_at, n.updated_at
		FROM call_node n
		JOIN degree d ON d.id = n.id
		ORDER BY d.degree DESC, n.package, n.symbol
		LIMIT ?`
	args = append(args, limit)

	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, fmt.Errorf("list key call nodes: %w", err)
	}
	defer rows.Close()

	var nodes []CallNode
	for rows.Next() {
		n, err := scanNodeRows(rows)
		if err != nil {
			return nil, err
		}
		nodes = append(nodes, *n)
	}
	return nodes, rows.Err()
}

// DeleteNode removes a call node by ID and its associated edges.
func (s *Store) DeleteNode(id int64) error {
	// Edges are cascade-deleted via foreign key, but we delete explicitly
	// to avoid depending on FK triggers being enabled.
	_, err := s.db.Exec(`DELETE FROM call_edge WHERE caller_id = ? OR callee_id = ?`, id, id)
	if err != nil {
		return fmt.Errorf("delete edges for node: %w", err)
	}
	_, err = s.db.Exec(`DELETE FROM call_node WHERE id = ?`, id)
	return err
}

// DeleteNodesByFile removes all call nodes (and their edges) for a given file path
// within a directory. This is used to purge stale call graph data after a file is
// mutated, so the agent can re-populate it with accurate information.
func (s *Store) DeleteNodesByFile(directory, filePath string) (int64, error) {
	tx, err := s.db.BeginTx(context.Background(), nil)
	if err != nil {
		return 0, fmt.Errorf("begin tx: %w", err)
	}
	defer tx.Rollback()

	// Delete edges referencing nodes in this file via subquery (single SQL statement).
	if _, err := tx.Exec(`
		DELETE FROM call_edge WHERE directory = ?
		  AND (caller_id IN (SELECT id FROM call_node WHERE directory = ? AND file_path = ?)
		       OR callee_id IN (SELECT id FROM call_node WHERE directory = ? AND file_path = ?))
	`, directory, directory, filePath, directory, filePath); err != nil {
		return 0, fmt.Errorf("delete edges for file: %w", err)
	}

	// Delete the nodes themselves.
	res, err := tx.Exec(`DELETE FROM call_node WHERE directory = ? AND file_path = ?`, directory, filePath)
	if err != nil {
		return 0, fmt.Errorf("delete nodes by file: %w", err)
	}
	deleted, _ := res.RowsAffected()
	if err := tx.Commit(); err != nil {
		return 0, fmt.Errorf("commit delete nodes by file: %w", err)
	}
	return deleted, nil
}

// ListNodeIDsByFile returns the set of node IDs belonging to a specific file path.
func (s *Store) ListNodeIDsByFile(directory, filePath string) (map[int64]struct{}, error) {
	rows, err := s.db.Query(`SELECT id FROM call_node WHERE directory = ? AND file_path = ?`, directory, filePath)
	if err != nil {
		return nil, fmt.Errorf("query node ids by file: %w", err)
	}
	defer rows.Close()
	ids := make(map[int64]struct{})
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return nil, fmt.Errorf("scan node id: %w", err)
		}
		ids[id] = struct{}{}
	}
	return ids, rows.Err()
}

// DeleteNodesByDirectory removes all call nodes and edges for a directory.
func (s *Store) DeleteNodesByDirectory(directory string) error {
	tx, err := s.db.BeginTx(context.Background(), nil)
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	defer tx.Rollback()
	if _, err := tx.Exec(`DELETE FROM call_edge WHERE directory = ?`, directory); err != nil {
		return fmt.Errorf("delete edges for directory: %w", err)
	}
	if _, err := tx.Exec(`DELETE FROM call_node WHERE directory = ?`, directory); err != nil {
		return fmt.Errorf("delete nodes for directory: %w", err)
	}
	return tx.Commit()
}

// ──── Edge CRUD ────

// AddEdge creates a call edge between a caller and callee.
func (s *Store) AddEdge(e CallEdge) (*CallEdge, error) {
	now := time.Now().UnixMilli()
	res, err := s.db.Exec(`
		INSERT INTO call_edge (directory, caller_id, callee_id, call_type, created_at)
		VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(directory, caller_id, callee_id, call_type) DO UPDATE SET
			created_at = excluded.created_at
	`, e.Directory, e.CallerID, e.CalleeID, string(e.CallType), now)
	if err != nil {
		return nil, fmt.Errorf("add call edge: %w", err)
	}
	id, _ := res.LastInsertId()
	e.ID = id
	e.CreatedAt = now
	return &e, nil
}

// AddEdgesBatch inserts multiple edges in a single transaction.
func (s *Store) AddEdgesBatch(edges []CallEdge) error {
	tx, err := s.db.BeginTx(context.Background(), nil)
	if err != nil {
		return fmt.Errorf("begin tx: %w", err)
	}
	defer tx.Rollback()

	stmt, err := tx.Prepare(`
		INSERT INTO call_edge (directory, caller_id, callee_id, call_type, created_at)
		VALUES (?, ?, ?, ?, ?)
		ON CONFLICT(directory, caller_id, callee_id, call_type) DO UPDATE SET
			created_at = excluded.created_at
	`)
	if err != nil {
		return fmt.Errorf("prepare edge insert: %w", err)
	}
	defer stmt.Close()

	now := time.Now().UnixMilli()
	inserted := 0
	for _, e := range edges {
		_, err := stmt.Exec(e.Directory, e.CallerID, e.CalleeID, string(e.CallType), now)
		if err != nil {
			slog.Warn("skip edge insert (dangling FK or constraint)", "caller", e.CallerID, "callee", e.CalleeID, "type", e.CallType, "err", err)
			continue
		}
		inserted++
	}
	if inserted == 0 && len(edges) > 0 {
		return fmt.Errorf("all %d edge inserts failed", len(edges))
	}
	return tx.Commit()
}

// CalleesOf returns all nodes that the given node calls, along with the edge info.
func (s *Store) CalleesOf(nodeID int64) ([]CalleeOfResult, error) {
	rows, err := s.db.Query(`
		SELECT e.id, e.directory, e.caller_id, e.callee_id, e.call_type, e.created_at,
		       n.id, n.directory, n.package, n.symbol, n.file_path, n.line, n.kind, n.signature, n.doc, n.created_at, n.updated_at
		FROM call_edge e
		JOIN call_node n ON n.id = e.callee_id
		WHERE e.caller_id = ?
		ORDER BY n.package, n.symbol
	`, nodeID)
	if err != nil {
		return nil, fmt.Errorf("query callees: %w", err)
	}
	defer rows.Close()

	var results []CalleeOfResult
	for rows.Next() {
		var e CallEdge
		var n CallNode
		var callType string
		var kind string
		if err := rows.Scan(&e.ID, &e.Directory, &e.CallerID, &e.CalleeID, &callType, &e.CreatedAt,
			&n.ID, &n.Directory, &n.Package, &n.Symbol, &n.FilePath, &n.Line, &kind, &n.Signature, &n.Doc, &n.CreatedAt, &n.UpdatedAt); err != nil {
			return nil, err
		}
		e.CallType = CallType(callType)
		n.Kind = NodeKind(kind)
		results = append(results, CalleeOfResult{Edge: e, Callee: n})
	}
	return results, rows.Err()
}

// CallersOf returns all nodes that call the given node, along with the edge info.
func (s *Store) CallersOf(nodeID int64) ([]CallerOfResult, error) {
	rows, err := s.db.Query(`
		SELECT e.id, e.directory, e.caller_id, e.callee_id, e.call_type, e.created_at,
		       n.id, n.directory, n.package, n.symbol, n.file_path, n.line, n.kind, n.signature, n.doc, n.created_at, n.updated_at
		FROM call_edge e
		JOIN call_node n ON n.id = e.caller_id
		WHERE e.callee_id = ?
		ORDER BY n.package, n.symbol
	`, nodeID)
	if err != nil {
		return nil, fmt.Errorf("query callers: %w", err)
	}
	defer rows.Close()

	var results []CallerOfResult
	for rows.Next() {
		var e CallEdge
		var n CallNode
		var callType string
		var kind string
		if err := rows.Scan(&e.ID, &e.Directory, &e.CallerID, &e.CalleeID, &callType, &e.CreatedAt,
			&n.ID, &n.Directory, &n.Package, &n.Symbol, &n.FilePath, &n.Line, &kind, &n.Signature, &n.Doc, &n.CreatedAt, &n.UpdatedAt); err != nil {
			return nil, err
		}
		e.CallType = CallType(callType)
		n.Kind = NodeKind(kind)
		results = append(results, CallerOfResult{Edge: e, Caller: n})
	}
	return results, rows.Err()
}

// ReachableFrom returns all nodes reachable from the given node via call edges
// (transitive closure up to maxDepth hops). maxDepth=0 means unlimited.
func (s *Store) ReachableFrom(nodeID int64, maxDepth int) ([]CallNode, error) {
	if maxDepth <= 0 {
		maxDepth = 20 // sensible default cap
	}

	// Iterative BFS using a visited set and batch edge queries per level.
	visited := map[int64]bool{nodeID: true}
	queue := []int64{nodeID}
	var result []CallNode

	for depth := 0; depth < maxDepth && len(queue) > 0; depth++ {
		// Batch query: fetch all callees for every node in the current level
		// using a single IN clause instead of N individual CalleesOf calls.
		callees, err := s.calleesOfBatch(queue)
		if err != nil {
			return nil, err
		}
		var nextQueue []int64
		for _, c := range callees {
			if !visited[c.Edge.CalleeID] {
				visited[c.Edge.CalleeID] = true
				nextQueue = append(nextQueue, c.Edge.CalleeID)
				result = append(result, c.Callee)
			}
		}
		queue = nextQueue
	}
	return result, nil
}

// calleesOfBatch fetches callees for multiple nodes in a single SQL query.
func (s *Store) calleesOfBatch(nodeIDs []int64) ([]CalleeOfResult, error) {
	if len(nodeIDs) == 0 {
		return nil, nil
	}
	// Build placeholder list for IN clause.
	placeholders := make([]string, len(nodeIDs))
	args := make([]any, len(nodeIDs))
	for i, id := range nodeIDs {
		placeholders[i] = "?"
		args[i] = id
	}
	query := fmt.Sprintf(`
		SELECT e.id, e.directory, e.caller_id, e.callee_id, e.call_type, e.created_at,
		       n.id, n.directory, n.package, n.symbol, n.file_path, n.line, n.kind, n.signature, n.doc, n.created_at, n.updated_at
		FROM call_edge e
		JOIN call_node n ON n.id = e.callee_id
		WHERE e.caller_id IN (%s)
		ORDER BY n.package, n.symbol
	`, strings.Join(placeholders, ","))

	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, fmt.Errorf("query callees batch: %w", err)
	}
	defer rows.Close()

	var results []CalleeOfResult
	for rows.Next() {
		var e CallEdge
		var n CallNode
		var callType string
		var kind string
		if err := rows.Scan(&e.ID, &e.Directory, &e.CallerID, &e.CalleeID, &callType, &e.CreatedAt,
			&n.ID, &n.Directory, &n.Package, &n.Symbol, &n.FilePath, &n.Line, &kind, &n.Signature, &n.Doc, &n.CreatedAt, &n.UpdatedAt); err != nil {
			return nil, err
		}
		e.CallType = CallType(callType)
		n.Kind = NodeKind(kind)
		results = append(results, CalleeOfResult{Edge: e, Callee: n})
	}
	return results, rows.Err()
}

// SearchNodes searches call nodes by full-text search using FTS5 when available,
// falling back to the original LIKE-based search. FTS5 provides tokenization,
// ranking (BM25), and substring matching far beyond the previous LIKE approach.
func (s *Store) SearchNodes(directory, query string, limit int) ([]CallNode, error) {
	if limit <= 0 {
		limit = 50
	}

	// Try FTS5 first. If the virtual table does not exist the query will fail,
	// in which case we fall back to the LIKE-based search.
	rows, err := s.db.Query(`
		SELECT n.id, n.directory, n.package, n.symbol, n.file_path, n.line, n.end_line, n.kind, n.signature, n.doc, n.created_at, n.updated_at
		FROM call_node_fts f
		JOIN call_node n ON n.id = f.rowid
		WHERE n.directory = ?
		  AND f MATCH ?
		ORDER BY rank
		LIMIT ?
	`, directory, query, limit)
	if err == nil {
		defer rows.Close()
		var nodes []CallNode
		for rows.Next() {
			n, err := scanNodeRows(rows)
			if err != nil {
				return nil, err
			}
			nodes = append(nodes, *n)
		}
		if err := rows.Err(); err != nil {
			return nil, err
		}
		if len(nodes) > 0 {
			return nodes, nil
		}
		// FTS5 returned empty — fall through to LIKE for prefix matching
	} else {
		slog.Debug("callgraph: FTS5 search failed, falling back to LIKE",
			"query", query, "err", err)
	}

	// Fallback: LIKE-based substring search using lower_symbol generated column
	// to avoid repeated LOWER() calls per row (up to 4x in ORDER BY).
	pattern := "%" + strings.ToLower(query) + "%"
	rows, err = s.db.Query(`
		SELECT id, directory, package, symbol, file_path, line, end_line, kind, signature, doc, created_at, updated_at
		FROM call_node
		WHERE directory = ?
		  AND (LOWER(symbol) LIKE ? OR LOWER(doc) LIKE ? OR LOWER(signature) LIKE ?)
		ORDER BY
		  CASE
			WHEN LOWER(symbol) = LOWER(?) THEN 0
			WHEN LOWER(symbol) LIKE LOWER(?) THEN 1
			ELSE 2
		  END,
		  package, symbol
		LIMIT ?
	`, directory, pattern, pattern, pattern, query, "%"+strings.ToLower(query)+"%", limit)
	if err != nil {
		return nil, fmt.Errorf("search call nodes: %w", err)
	}
	defer rows.Close()

	var nodes []CallNode
	for rows.Next() {
		n, err := scanNodeRows(rows)
		if err != nil {
			return nil, err
		}
		nodes = append(nodes, *n)
	}
	return nodes, rows.Err()
}

// ListEdgesByDirectory returns all call edges for a directory.
func (s *Store) ListEdgesByDirectory(directory string) ([]CallEdge, error) {
	rows, err := s.db.Query(`
		SELECT id, directory, caller_id, callee_id, call_type, created_at
		FROM call_edge WHERE directory = ?
		ORDER BY caller_id, callee_id
	`, directory)
	if err != nil {
		return nil, fmt.Errorf("list call edges: %w", err)
	}
	defer rows.Close()

	var edges []CallEdge
	for rows.Next() {
		e, err := scanEdgeRow(rows)
		if err != nil {
			return nil, err
		}
		edges = append(edges, e)
	}
	return edges, rows.Err()
}

// ListEdgesByDirectoryForKeyNodes returns edges whose endpoints are both in the
// top key-node set selected by ListKeyNodesByDirectory.
func (s *Store) ListEdgesByDirectoryForKeyNodes(directory string, limit int) ([]CallEdge, error) {
	if limit <= 0 {
		return s.ListEdgesByDirectory(directory)
	}

	rows, err := s.db.Query(`
		WITH top_nodes AS (
			SELECT n.id
			FROM call_node n
			LEFT JOIN call_edge degree_edge
			  ON degree_edge.directory = n.directory
			 AND (degree_edge.caller_id = n.id OR degree_edge.callee_id = n.id)
			WHERE n.directory = ?
			GROUP BY n.id
			ORDER BY COUNT(degree_edge.id) DESC, n.package, n.symbol
			LIMIT ?
		)
		SELECT e.id, e.directory, e.caller_id, e.callee_id, e.call_type, e.created_at
		FROM call_edge e
		JOIN top_nodes caller ON caller.id = e.caller_id
		JOIN top_nodes callee ON callee.id = e.callee_id
		WHERE e.directory = ?
		ORDER BY e.caller_id, e.callee_id
	`, directory, limit, directory)
	if err != nil {
		return nil, fmt.Errorf("list key call edges: %w", err)
	}
	defer rows.Close()

	var edges []CallEdge
	for rows.Next() {
		e, err := scanEdgeRow(rows)
		if err != nil {
			return nil, err
		}
		edges = append(edges, e)
	}
	return edges, rows.Err()
}

// Stats returns the count of nodes and edges for a directory.
func (s *Store) Stats(directory string) (nodes int, edges int, err error) {
	row := s.db.QueryRow(`SELECT COUNT(*) FROM call_node WHERE directory = ?`, directory)
	if err := row.Scan(&nodes); err != nil {
		return 0, 0, err
	}
	row = s.db.QueryRow(`SELECT COUNT(*) FROM call_edge WHERE directory = ?`, directory)
	if err := row.Scan(&edges); err != nil {
		return 0, 0, err
	}
	return nodes, edges, nil
}

// ──── Internal helpers ────

func scanEdgeRow(rows *sql.Rows) (CallEdge, error) {
	var e CallEdge
	var callType string
	if err := rows.Scan(&e.ID, &e.Directory, &e.CallerID, &e.CalleeID, &callType, &e.CreatedAt); err != nil {
		return CallEdge{}, err
	}
	e.CallType = CallType(callType)
	return e, nil
}

func scanNode(row *sql.Row) (*CallNode, error) {
	var n CallNode
	var kind string
	err := row.Scan(&n.ID, &n.Directory, &n.Package, &n.Symbol, &n.FilePath, &n.Line, &n.EndLine, &kind, &n.Signature, &n.Doc, &n.CreatedAt, &n.UpdatedAt)
	if err == sql.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("scan call node: %w", err)
	}
	n.Kind = NodeKind(kind)
	return &n, nil
}

func scanNodeRows(rows *sql.Rows) (*CallNode, error) {
	var n CallNode
	var kind string
	err := rows.Scan(&n.ID, &n.Directory, &n.Package, &n.Symbol, &n.FilePath, &n.Line, &n.EndLine, &kind, &n.Signature, &n.Doc, &n.CreatedAt, &n.UpdatedAt)
	if err != nil {
		return nil, err
	}
	n.Kind = NodeKind(kind)
	return &n, nil
}
