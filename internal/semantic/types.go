package semantic

import "github.com/prasenjeet-symon/minicode/internal/callgraph"

// SymbolKind mirrors callgraph node kinds for compatibility.
type SymbolKind = callgraph.NodeKind

// CallType mirrors callgraph relationship types.
type CallType = callgraph.CallType

// QueryMode selects index-only vs LSP-enhanced resolution.
type QueryMode string

const (
	ModeFast    QueryMode = "fast"
	ModePrecise QueryMode = "precise"
)

// Confidence indicates how a hit was resolved.
type Confidence string

const (
	ConfidenceIndexOnly   Confidence = "index_only"
	ConfidenceLSPVerified Confidence = "lsp_verified"
)

// Query is the unified semantic search input.
type Query struct {
	Directory string
	Text      string
	File      string
	Package   string
	Kind      SymbolKind
	Line      int
	Limit     int
	Mode      QueryMode
	Compact   bool
}

// SymbolRef identifies a symbol for definition/references/call queries.
type SymbolRef struct {
	ID        int64
	Directory string
	Package   string
	Name      string
	FilePath  string
	Line      int
}

// SymbolHit is a query result row.
type SymbolHit struct {
	ID            int64      `json:"id"`
	Directory     string     `json:"directory"`
	Language      string     `json:"language,omitempty"`
	Package       string     `json:"package"`
	Name          string     `json:"name"`
	QualifiedName string     `json:"qualifiedName"`
	Kind          SymbolKind `json:"kind"`
	FilePath      string     `json:"filePath"`
	Line          int        `json:"line"`
	EndLine       int        `json:"endLine,omitempty"`
	Signature     string     `json:"signature,omitempty"`
	Doc           string     `json:"doc,omitempty"`
	Confidence    Confidence `json:"confidence,omitempty"`
}

// CallEdgeHit is a directed relationship between two symbols.
type CallEdgeHit struct {
	ID         int64    `json:"id"`
	Directory  string   `json:"directory"`
	Caller     SymbolHit `json:"caller"`
	Callee     SymbolHit `json:"callee"`
	CallType   CallType `json:"callType"`
	FilePath   string   `json:"filePath"`
	Line       int      `json:"line"`
}

// ImportHit is an import record for a source file.
type ImportHit struct {
	ID         int64  `json:"id"`
	Directory  string `json:"directory"`
	FilePath   string `json:"filePath"`
	ImportPath string `json:"importPath"`
	Alias      string `json:"alias,omitempty"`
	Line       int     `json:"line"`
	IsStdlib   bool   `json:"isStdlib,omitempty"`
}

// IndexStats summarizes indexed data for a workspace directory.
type IndexStats struct {
	Symbols int `json:"symbols"`
	Imports int `json:"imports"`
	Calls   int `json:"calls"`
	Partial bool `json:"partial,omitempty"`
}

// NeighborsResult combines a symbol with its direct callers and callees.
type NeighborsResult struct {
	Symbol  SymbolHit     `json:"symbol"`
	Callers []CallEdgeHit `json:"callers"`
	Callees []CallEdgeHit `json:"callees"`
	Partial bool          `json:"partial,omitempty"`
}

// BuildProgress reports incremental build status.
type BuildProgress struct {
	FilesDone      int `json:"filesDone"`
	FilesTotal     int `json:"filesTotal"`
	SymbolsWritten int `json:"symbolsWritten"`
	CallsWritten   int `json:"callsWritten"`
	Phase          string `json:"phase"`
}
