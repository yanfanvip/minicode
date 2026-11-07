package semantic

import "github.com/prasenjeet-symon/minicode/internal/callgraph"

// SymbolKind mirrors callgraph node kinds for compatibility.
type SymbolKind = callgraph.NodeKind

// CallType mirrors callgraph relationship types.
type CallType = callgraph.CallType

// Confidence indicates how a hit was resolved.
type Confidence string

const (
	ConfidenceIndexOnly Confidence = "index_only"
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
	// Score is the BM25 relevance score (negative; lower = better match). Zero when unavailable.
	Score float64 `json:"score,omitempty"`
	// CallersCount is the in-degree (number of callers). Zero when not loaded.
	CallersCount int `json:"callersCount,omitempty"`
	// CalleesCount is the out-degree (number of callees). Zero when not loaded.
	CalleesCount int `json:"calleesCount,omitempty"`
}

// CallEdgeHit is a directed relationship between two symbols.
type CallEdgeHit struct {
	ID        int64     `json:"id"`
	Directory string    `json:"directory"`
	Caller    SymbolHit `json:"caller"`
	Callee    SymbolHit `json:"callee"`
	CallType  CallType  `json:"callType"`
	FilePath  string    `json:"filePath"`
	Line      int       `json:"line"`
}

// ImportHit is an import record for a source file.
type ImportHit struct {
	ID         int64  `json:"id"`
	Directory  string `json:"directory"`
	FilePath   string `json:"filePath"`
	ImportPath string `json:"importPath"`
	Alias      string `json:"alias,omitempty"`
	Line       int    `json:"line"`
	IsStdlib   bool   `json:"isStdlib,omitempty"`
}

// IndexStats summarizes indexed data for a workspace directory.
type IndexStats struct {
	Symbols int  `json:"symbols"`
	Imports int  `json:"imports"`
	Calls   int  `json:"calls"`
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
	FilesDone      int    `json:"filesDone"`
	FilesTotal     int    `json:"filesTotal"`
	SymbolsWritten int    `json:"symbolsWritten"`
	CallsWritten   int    `json:"callsWritten"`
	Phase          string `json:"phase"`
}

// SyncReport is the outcome of an incremental sync: what was found stale, and what
// was done about it. The file lists are what makes a "nothing to do" answer
// trustworthy — an empty report with zero counts says the index matched the tree,
// not that the check failed to look.
type SyncReport struct {
	Added    []string `json:"added,omitempty"`
	Modified []string `json:"modified,omitempty"`
	Removed  []string `json:"removed,omitempty"`

	FilesSynced    int      `json:"filesSynced"`
	FilesRemoved   int      `json:"filesRemoved"`
	SymbolsWritten int      `json:"symbolsWritten"`
	CallsWritten   int      `json:"callsWritten"`
	Errors         []string `json:"errors,omitempty"`
}

// Changed reports whether the index differs from the source tree.
func (r *SyncReport) Changed() bool {
	return len(r.Added)+len(r.Modified)+len(r.Removed) > 0
}

// ExploreResult bundles search + callers + callees + refs count for a single symbol
// into one call, reducing typical exploration from 4 tool calls to 1 (D1).
type ExploreResult struct {
	Symbol      SymbolHit     `json:"symbol"`
	Score       float64       `json:"score,omitempty"`
	Callers     []CallEdgeHit `json:"callers,omitempty"`
	Callees     []CallEdgeHit `json:"callees,omitempty"`
	RefsCount   int           `json:"refsCount,omitempty"`
	IsTopResult bool          `json:"isTopResult,omitempty"`
}
