package semindex

import (
	"time"

	"github.com/prasenjeet-symon/minicode/internal/callgraph"
)

// SymbolRecord is a row in symbol_index.
type SymbolRecord struct {
	ID            int64
	Directory     string
	Language      string
	Package       string
	Name          string
	QualifiedName string
	Kind          callgraph.NodeKind
	FilePath      string
	Line          int
	EndLine       int
	Signature     string
	Doc           string
	StartByte     int
	EndByte       int
	CreatedAt     int64
	UpdatedAt     int64
	// Visibility is "exported" or "private"; it gates dead-code confidence
	// because an exported symbol may have consumers outside this workspace.
	Visibility string
	// Flags records properties that make a symbol unsafe to call dead.
	Flags SymbolFlags
	// TypeRef is the member's declared type, which is what lets a member chain
	// resolve past its first hop.
	TypeRef string
	// Source names the backend that produced this record; empty means the
	// tree-sitter baseline.
	Source string
}

// ImportRecord is a row in import_index.
type ImportRecord struct {
	ID         int64
	Directory  string
	FilePath   string
	ImportPath string
	Alias      string
	Line       int
	IsStdlib   bool
	CreatedAt  int64
	UpdatedAt  int64
}

// CallRecord is a row in call_index.
type CallRecord struct {
	ID              int64
	Directory       string
	CallerSymbolID  int64
	CalleeSymbolID  int64
	CallType        callgraph.CallType
	FilePath        string
	Line            int
	StartByte       int
	EndByte         int
	CreatedAt       int64
	// Roles is a SCIP SymbolRole bitmask for this occurrence.
	Roles SymbolRole
	// Source names the backend that produced this edge.
	Source string
}

// SearchFilter narrows symbol_index queries.
type SearchFilter struct {
	Directory string
	Text      string
	File      string
	Package   string
	Kind      callgraph.NodeKind
	Limit     int
}

// SymbolKey maps package+name to symbol id during builds.
type SymbolKey struct {
	Package string
	Name    string
}

func nowMillis() int64 {
	return time.Now().UnixMilli()
}

func QualifiedName(pkg, name string) string {
	if pkg == "" {
		return name
	}
	return pkg + "." + name
}
