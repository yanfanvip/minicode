package semantic

import (
	"context"
	"sync"

	"github.com/prasenjeet-symon/minicode/internal/callgraph"
	"github.com/prasenjeet-symon/minicode/internal/db"
	semindex "github.com/prasenjeet-symon/minicode/internal/semantic/index"
	"github.com/prasenjeet-symon/minicode/internal/semantic/indexer/pipeline"
	"github.com/prasenjeet-symon/minicode/internal/semantic/lsp"
)

// Service implements API for a workspace database.
type Service struct {
	*Engine
	index    *semindex.Store
	legacy   *callgraph.Store
	pipeline *pipeline.Pipeline
	lsp      *lsp.Manager
	buildMu  sync.Mutex
}

// NewService wires index, legacy callgraph, and LSP for a workspace.
func NewService(database *db.DB, directory string) *Service {
	idx := semindex.NewStore(database)
	leg := callgraph.NewStore(database)
	lspMgr := lsp.NewManager(directory)
	pipe := pipeline.NewPipeline(idx, leg)
	s := &Service{
		index:    idx,
		legacy:   leg,
		pipeline: pipe,
		lsp:      lspMgr,
	}
	s.Engine = NewEngine(idx, leg, lspMgr)
	return s
}

// IndexStore returns the semantic index store.
func (s *Service) IndexStore() *semindex.Store { return s.index }

// LegacyStore returns the callgraph store (transition).
func (s *Service) LegacyStore() *callgraph.Store { return s.legacy }

// SetProgressHook registers build progress callbacks (SSE).
func (s *Service) SetProgressHook(fn pipeline.ProgressFunc) {
	s.pipeline.OnProgress = fn
}

// SetPartial marks whether call edges are still building.
func (s *Service) SetPartial(v bool) {
	s.Engine.Partial = v
}

// Build runs the parallel index pipeline.
func (s *Service) Build(ctx context.Context, directory string, rebuild bool) (*BuildProgress, error) {
	s.buildMu.Lock()
	defer s.buildMu.Unlock()
	s.SetPartial(true)
	defer s.SetPartial(false)

	res, err := s.pipeline.Run(ctx, directory, rebuild)
	if err != nil {
		return nil, err
	}
	return &BuildProgress{
		FilesDone:      res.FilesProcessed,
		FilesTotal:     res.FilesProcessed,
		SymbolsWritten: res.SymbolsWritten,
		CallsWritten:   res.CallsWritten,
		Phase:          "done",
	}, nil
}

// SyncFile re-indexes one file into semantic indexes and legacy callgraph.
func (s *Service) SyncFile(ctx context.Context, directory, relPath string) error {
	if s.pipeline == nil {
		return callgraph.SyncFileIfSource(s.legacy, directory, relPath)
	}
	return s.pipeline.SyncFile(ctx, directory, relPath)
}
