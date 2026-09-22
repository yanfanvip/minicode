package server

import (
	"context"
	"fmt"
	"os"
	"strings"

	"github.com/prasenjeet-symon/minicode/internal/db"
	"github.com/prasenjeet-symon/minicode/internal/mcp"
	"github.com/prasenjeet-symon/minicode/internal/session"
	"github.com/prasenjeet-symon/minicode/internal/websearch"
)

func (s *Server) webSearchEnabled(globalDB *db.DB) bool {
	if strings.EqualFold(os.Getenv("MINICODE_SEARCH_ENABLED"), "true") {
		return true
	}
	cfg, err := session.GetSearchConfig(globalDB)
	return err == nil && cfg.Enabled
}

func (s *Server) webSearchConnected(_ context.Context, _ string) bool {
	return s.webSearchEnabled(s.globalDB)
}

func (s *Server) runWebSearch(ctx context.Context, _ session.SessionID, query string) (string, error) {
	if !s.webSearchEnabled(s.globalDB) {
		return "", fmt.Errorf("web search is disabled — enable it in Settings → General")
	}

	return websearch.SearchResearch(ctx, query)
}

func (s *Server) applyWebSearchConfig(ctx context.Context, directory string, _ bool) error {
	if err := mcp.RemoveGlobalWebsearch(); err != nil {
		return err
	}
	if s.mcpManager == nil {
		return nil
	}
	return s.mcpManager.Reload(ctx, directory)
}
