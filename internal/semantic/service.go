package semantic

import (
	"context"
	"sync"

	"github.com/prasenjeet-symon/minicode/internal/callgraph"
	"github.com/prasenjeet-symon/minicode/internal/db"
	semindex "github.com/prasenjeet-symon/minicode/internal/semantic/index"
	"github.com/prasenjeet-symon/minicode/internal/semantic/indexer/pipeline"
)

// Service implements API for a workspace database.
type Service struct {
	*Engine
	index    *semindex.Store
	legacy   *callgraph.Store
	pipeline *pipeline.Pipeline
	buildMu  sync.Mutex
}

// NewService wires the semantic index and legacy callgraph for a workspace.
func NewService(database *db.DB) *Service {
	idx := semindex.NewStore(database)
	leg := callgraph.NewStore(database)
	pipe := pipeline.NewPipeline(idx, leg)
	s := &Service{
		index:    idx,
		legacy:   leg,
		pipeline: pipe,
	}
	s.Engine = NewEngine(idx, leg)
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
// It holds buildMu to serialize against concurrent SyncFile / SyncFiles / Build
// calls — each spawn NumCPU/2 tree-sitter workers, so running more than one at a
// time wastes CPU and causes contention on the SQLite database.
func (s *Service) SyncFile(ctx context.Context, directory, relPath string) error {
	if s.pipeline == nil {
		return callgraph.SyncFileIfSource(s.legacy, directory, relPath)
	}
	s.buildMu.Lock()
	defer s.buildMu.Unlock()
	return s.pipeline.SyncFile(ctx, directory, relPath)
}

// SyncFiles re-indexes several files in one pass.
func (s *Service) SyncFiles(ctx context.Context, directory string, relPaths []string) (*SyncReport, error) {
	if s.pipeline == nil {
		for _, rel := range relPaths {
			if err := callgraph.SyncFileIfSource(s.legacy, directory, rel); err != nil {
				return nil, err
			}
		}
		return &SyncReport{FilesSynced: len(relPaths)}, nil
	}
	// Held against a concurrent full build: both write the same rows, and the build
	// deletes the whole workspace first when rebuilding.
	s.buildMu.Lock()
	defer s.buildMu.Unlock()

	res, err := s.pipeline.SyncFiles(ctx, directory, relPaths)
	if err != nil {
		return nil, err
	}
	return syncReportOf(res, nil), nil
}

// SyncChanged brings the index up to date with the source tree, re-indexing only
// what changed since the last index and dropping files that are gone.
//
// This is the incremental counterpart of Build. Build re-reads the whole tree; this
// re-reads what the recorded index times say is stale, which is what a request to
// refresh after some edits actually needs.
func (s *Service) SyncChanged(ctx context.Context, directory string) (*SyncReport, error) {
	if s.pipeline == nil {
		return &SyncReport{}, nil
	}
	s.buildMu.Lock()
	defer s.buildMu.Unlock()

	res, changes, err := s.pipeline.SyncChanged(ctx, directory)
	if err != nil {
		return nil, err
	}
	return syncReportOf(res, changes), nil
}

// SyncChangedIfIdle is SyncChanged for callers that must not block: it gives up
// when a full build holds the lock. Skipping is safe there — the build is reading
// the same tree and will leave the index newer than this sync would have.
//
// The distinction matters for the automatic sync after a shell command, which runs
// inside a tool call. Waiting on a build that takes minutes would look like a hung
// tool.
func (s *Service) SyncChangedIfIdle(ctx context.Context, directory string) (*SyncReport, bool, error) {
	if s.pipeline == nil {
		return &SyncReport{}, true, nil
	}
	if !s.buildMu.TryLock() {
		return nil, false, nil
	}
	defer s.buildMu.Unlock()

	res, changes, err := s.pipeline.SyncChanged(ctx, directory)
	if err != nil {
		return nil, true, err
	}
	return syncReportOf(res, changes), true, nil
}

// DetectChanged reports what the index is missing without changing anything.
func (s *Service) DetectChanged(_ context.Context, directory string) (*SyncReport, error) {
	if s.pipeline == nil {
		return &SyncReport{}, nil
	}
	changes, err := pipeline.DetectChanges(s.index, directory)
	if err != nil {
		return nil, err
	}
	return syncReportOf(nil, changes), nil
}

func syncReportOf(res *pipeline.SyncResult, changes *pipeline.FileChanges) *SyncReport {
	out := &SyncReport{}
	if changes != nil {
		out.Added = changes.Added
		out.Modified = changes.Modified
		out.Removed = changes.Removed
	}
	if res != nil {
		out.FilesSynced = res.FilesSynced
		out.FilesRemoved = res.FilesRemoved
		out.SymbolsWritten = res.SymbolsWritten
		out.CallsWritten = res.CallsWritten
		out.Errors = res.Errors
	}
	return out
}
