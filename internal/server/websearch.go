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

	userMsgID := s.latestUserMessageID(sessionID)
	if !s.claimWebSearch(sessionID, userMsgID) {
		return "", websearch.ErrSearchAlreadyUsed
	}

	result, err := websearch.SearchResearch(ctx, query)
	if err != nil {
		s.releaseWebSearch(sessionID, userMsgID)
		return "", err
	}
	return result, nil
}

func (s *Server) latestUserMessageID(sessionID session.SessionID) session.MessageID {
	if sessionID == "" {
		return ""
	}
	store := s.pool.StoreForSession(sessionID)
	if store == nil {
		store = s.storeForDir(s.dir)
	}
	if store == nil {
		return ""
	}
	msgs, err := store.GetMessages(sessionID, "", 1000)
	if err != nil {
		return ""
	}
	var latest session.MessageID
	var latestAt int64
	for _, m := range msgs {
		if m.Info.Role != session.RoleUser {
			continue
		}
		if m.Info.CreatedAt >= latestAt {
			latestAt = m.Info.CreatedAt
			latest = m.Info.ID
		}
	}
	return latest
}

// claimWebSearch allows at most one web_search per user message in a session.
func (s *Server) claimWebSearch(sessionID session.SessionID, userMsgID session.MessageID) bool {
	if sessionID == "" || userMsgID == "" {
		return true
	}
	s.searchUsedMu.Lock()
	defer s.searchUsedMu.Unlock()
	if s.searchUsed == nil {
		s.searchUsed = make(map[session.SessionID]session.MessageID)
	}
	if existing, ok := s.searchUsed[sessionID]; ok && existing == userMsgID {
		return false
	}
	s.searchUsed[sessionID] = userMsgID
	return true
}

func (s *Server) releaseWebSearch(sessionID session.SessionID, userMsgID session.MessageID) {
	if sessionID == "" || userMsgID == "" {
		return
	}
	s.searchUsedMu.Lock()
	defer s.searchUsedMu.Unlock()
	if s.searchUsed != nil && s.searchUsed[sessionID] == userMsgID {
		delete(s.searchUsed, sessionID)
	}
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
