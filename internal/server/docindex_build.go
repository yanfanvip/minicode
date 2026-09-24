package server

import (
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

// Building the doc RAG index is now only triggered explicitly via
// handleBuildDocIndex (see docindex_routes.go) — opening a workspace no longer
// auto-starts an index build in the background.
