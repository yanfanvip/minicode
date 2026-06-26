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

func (s *Server) runWebSearch(ctx context.Context, sessionID session.SessionID, query string) (string, error) {
	if !s.webSearchEnabled(s.globalDB) {
		return "", fmt.Errorf("web search is disabled — enable it in Settings → General")
	}
	if !s.claimWebSearch(sessionID) {
		return "", websearch.ErrSearchAlreadyUsed
	}
	return websearch.SearchResearch(ctx, query)
}

func (s *Server) claimWebSearch(sessionID session.SessionID) bool {
	if sessionID == "" {
		return true
	}
	s.searchUsedMu.Lock()
	defer s.searchUsedMu.Unlock()
	if s.searchUsed == nil {
		s.searchUsed = make(map[session.SessionID]bool)
	}
	if s.searchUsed[sessionID] {
		return false
	}
	s.searchUsed[sessionID] = true
	return true
}

func (s *Server) clearWebSearchUsage(sessionID session.SessionID) {
	if sessionID == "" {
		return
	}
	s.searchUsedMu.Lock()
	defer s.searchUsedMu.Unlock()
	if s.searchUsed != nil {
		delete(s.searchUsed, sessionID)
	}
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
