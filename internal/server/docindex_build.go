package server

import (
	"context"
	"fmt"
	"log/slog"

	"github.com/prasenjeet-symon/minicode/internal/docindex"
	"github.com/prasenjeet-symon/minicode/internal/indexer"
)

// docIndexFinalizeOptions wires embedding for a workspace.
func (s *Server) docIndexFinalizeOptions(ws *WorkspaceHandle, dir string) docindex.FinalizeOptions {
	embedder, err := s.docEmbedder()
	if err != nil {
		slog.Warn("doc embedding unavailable during index build", "err", err)
	}
	return docindex.FinalizeOptions{
		WorkspaceDir: dir,
		Embedder:     embedder,
		SectionText: func(docPath string, pageNum int) (string, error) {
			pages, err := indexer.ExtractTextFile(docPath)
			if err != nil {
				return "", err
			}
			if pt, ok := indexer.PageTextByNumber(pages, pageNum); ok {
				return pt.Text, nil
			}
			return "", fmt.Errorf("page %d not found", pageNum)
		},
	}
}

// scheduleDocIndexEnsureOnce kicks off a background document index build the
// first time a workspace is accessed via API after startup.
func (s *Server) scheduleDocIndexEnsureOnce(dir string) {
	if s == nil || !s.acceptingRequests {
		return
	}
	dir = NormalizePath(dir)
	if dir == "" {
		return
	}
	s.docindexMu.Lock()
	if s.docEnsureScheduled == nil {
		s.docEnsureScheduled = make(map[string]struct{})
	}
	if _, scheduled := s.docEnsureScheduled[dir]; scheduled {
		s.docindexMu.Unlock()
		return
	}
	s.docEnsureScheduled[dir] = struct{}{}
	s.docindexMu.Unlock()
	go s.EnsureDocIndexBuilt(dir)
}

// EnsureDocIndexBuilt indexes documents in the background without any LLM tokens.
func (s *Server) EnsureDocIndexBuilt(dir string) {
	dir = NormalizePath(dir)
	if dir == "" {
		return
	}

	s.docindexMu.Lock()
	if s.docindexRunning {
		s.docindexMu.Unlock()
		return
	}
	s.docindexRunning = true
	s.docindexMu.Unlock()

	defer func() {
		if r := recover(); r != nil {
			slog.Error("docindex auto-build panicked", "dir", dir, "recover", r)
		}
		s.docindexMu.Lock()
		s.docindexRunning = false
		s.indexerProgress = nil
		s.docindexMu.Unlock()
		if s.bus != nil {
			s.bus.Publish("docindex.built", map[string]string{"directory": dir})
		}
	}()

	ws, err := s.openWorkspace(dir)
	if err != nil {
		slog.Warn("docindex auto-build: workspace unavailable", "dir", dir, "err", err)
		return
	}

	idx := indexer.New(dir, ws.DocindexStore).
		WithFinalize(s.docIndexFinalizeOptions(ws, dir))

	s.docindexMu.Lock()
	s.indexerProgress = idx.Progress()
	s.docindexMu.Unlock()

	slog.Debug("docindex auto-build started", "dir", dir)
	if err := idx.Run(context.Background()); err != nil {
		slog.Error("docindex auto-build failed", "dir", dir, "err", err)
	}
}
