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
	Stats(ctx context.Context, directory string) (*IndexStats, error)
	SyncFile(ctx context.Context, directory, relPath string) error
	DeleteFileIndex(ctx context.Context, directory, relPath string) error
	Build(ctx context.Context, directory string, rebuild bool) (*BuildProgress, error)
}
