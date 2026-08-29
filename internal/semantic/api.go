package semantic

import "context"

// API is the unified semantic query and index interface.
type API interface {
	Search(ctx context.Context, q Query) ([]SymbolHit, error)
	Lookup(ctx context.Context, q Query) ([]SymbolHit, error)
	Definition(ctx context.Context, ref SymbolRef) (*SymbolHit, error)
	References(ctx context.Context, ref SymbolRef, limit int) ([]SymbolHit, error)
	Callers(ctx context.Context, ref SymbolRef, limit int) ([]CallEdgeHit, error)
	Callees(ctx context.Context, ref SymbolRef, limit int) ([]CallEdgeHit, error)
	Neighbors(ctx context.Context, q Query, depth int) (*NeighborsResult, error)
	Imports(ctx context.Context, directory, file string) ([]ImportHit, error)
	// Module groups the files that make up a named area of the codebase.
	Module(ctx context.Context, directory, query string, limit int) (*ModuleResult, error)
	// ReferencesDetailed lists occurrences reaching a symbol, flagging test usage.
	ReferencesDetailed(ctx context.Context, ref SymbolRef, limit int) ([]ReferenceDetail, error)
	// Implementations reports structurally matched interface relationships.
	Implementations(ctx context.Context, ref SymbolRef) (*ImplementationsResult, error)
	// Reachable walks outward over call and implementation edges.
	Reachable(ctx context.Context, directory string, symbolID int64, maxDepth int) ([]ReachableSymbolHit, error)
	// Accesses reports who writes and who reads a symbol (not data flow).
	Accesses(ctx context.Context, ref SymbolRef, limit int) (*AccessesResult, error)
	// Architecture builds the package dependency graph, including cycles.
	Architecture(ctx context.Context, directory string) (*ArchitectureResult, error)
	// ScanRules runs the syntax-decidable finding rules over a workspace.
	ScanRules(ctx context.Context, directory string, limit int) (*RuleScanResult, error)
	// Unreferenced reports symbols no indexed reference reaches, as candidates.
	Unreferenced(ctx context.Context, directory string, kinds []string, limit int) (*UnreferencedResult, error)
	// APIMisuse detects common API misuse patterns from the semantic index.
	APIMisuse(ctx context.Context, directory string, limit int) (*APIMisuseResult, error)
	// UnusedDeps reports declared but unused dependencies.
	UnusedDeps(ctx context.Context, directory string) (*UnusedDepResult, error)
	// GoDiagnostics runs Go static analysis passes for deep diagnostics.
	GoDiagnostics(ctx context.Context, directory string, limit int) (*GoDiagnosticResult, error)
	Stats(ctx context.Context, directory string) (*IndexStats, error)
	// Explore bundles search + callers + callees + refs count into a single call (D1).
	Explore(ctx context.Context, q Query, callerLimit, calleeLimit int) ([]ExploreResult, error)
	SyncFile(ctx context.Context, directory, relPath string) error
	// SyncFiles re-indexes several files in one pass, sharing the lookup tables.
	SyncFiles(ctx context.Context, directory string, relPaths []string) (*SyncReport, error)
	// SyncChanged re-indexes only what changed since the last index. It is the
	// incremental answer to "the code moved on, catch the graph up".
	SyncChanged(ctx context.Context, directory string) (*SyncReport, error)
	// DetectChanged reports staleness without writing anything.
	DetectChanged(ctx context.Context, directory string) (*SyncReport, error)
	DeleteFileIndex(ctx context.Context, directory, relPath string) error
	Build(ctx context.Context, directory string, rebuild bool) (*BuildProgress, error)
}
