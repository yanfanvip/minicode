package server

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"github.com/prasenjeet-symon/minicode/internal/mcp"
)

func (s *Server) handleGetMCPConfig(w http.ResponseWriter, r *http.Request) {
	dir := s.resolveDir(r)
	if s.mcpManager == nil {
		http.Error(w, "mcp manager unavailable", http.StatusInternalServerError)
		return
	}

	raw, projectPath, merged, err := s.mcpManager.ReadRawConfig(dir)
	if err != nil {
		http.Error(w, "failed to read mcp config: "+err.Error(), http.StatusInternalServerError)
		return
	}

	_, globalPath := s.mcpManager.ConfigPaths(dir)
	connected, toolCount, summary := s.mcpManager.Status(dir)

	var hub *mcp.Hub
	var probeErrors map[string]string
	if connected {
		if h, _, _ := s.mcpManager.ensureHub(r.Context()); h != nil {
			hub = h
		}
	} else if merged != nil && len(merged.EnabledServers()) > 0 {
		ctx, cancel := context.WithTimeout(r.Context(), 90*time.Second)
		defer cancel()
		_, _, _, probeErrors = probeMCPFile(ctx, merged)
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"directory":        dir,
		"configPath":       projectPath,
		"globalConfigPath": globalPath,
		"raw":              raw,
		"connected":        connected,
		"toolCount":        toolCount,
		"activeCommand":    summary,
		"servers":          serverStatusList(merged, hub, probeErrors),
	})
}

func (s *Server) handleSetMCPConfig(w http.ResponseWriter, r *http.Request) {
	dir := s.resolveDir(r)
	if s.mcpManager == nil {
		http.Error(w, "mcp manager unavailable", http.StatusInternalServerError)
		return
	}

	var body struct {
		Raw string `json:"raw"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, "invalid request body", http.StatusBadRequest)
		return
	}

	if _, err := s.mcpManager.SaveRawConfig(dir, body.Raw); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 90*time.Second)
	defer cancel()

	reloadErr := s.mcpManager.Reload(ctx, dir)
	connected, toolCount, summary := s.mcpManager.Status(dir)

	merged, err := s.mcpManager.LoadConfig()
	if err != nil {
		http.Error(w, "failed to load mcp config: "+err.Error(), http.StatusInternalServerError)
		return
	}
	configPath, _ := s.mcpManager.ConfigPaths(dir)
	var hub *mcp.Hub
	var probeErrors map[string]string
	if h, _, _ := s.mcpManager.ensureHub(ctx); h != nil {
		hub = h
	}
	if merged != nil && len(merged.EnabledServers()) > 0 && (reloadErr != nil || !connected) {
		_, _, _, probeErrors = probeMCPFile(ctx, merged)
	}

	resp := map[string]any{
		"directory":        dir,
		"configPath":       configPath,
		"raw":              body.Raw,
		"connected":        connected,
		"toolCount":        toolCount,
		"activeCommand":    summary,
		"servers":          serverStatusList(merged, hub, probeErrors),
	}
	if reloadErr != nil && merged != nil && len(merged.EnabledServers()) > 0 {
		resp["error"] = reloadErr.Error()
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleValidateMCPConfig(w http.ResponseWriter, r *http.Request) {
	dir := s.resolveDir(r)

	var body struct {
		Raw string `json:"raw"`
	}
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		http.Error(w, "invalid request body", http.StatusBadRequest)
		return
	}

	cfg, err := mcp.ParseRaw(body.Raw)
	if err != nil {
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":    false,
			"error": err.Error(),
		})
		return
	}

	enabled := cfg.EnabledServers()
	if len(enabled) == 0 {
		writeJSON(w, http.StatusOK, map[string]any{
			"ok":        true,
			"connected": 0,
			"toolCount": 0,
			"tools":     []string{},
			"servers":   serverStatusList(cfg, nil, nil),
		})
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 90*time.Second)
	defer cancel()

	connected, toolCount, toolNames, probeErrors := probeMCPFile(ctx, cfg)
	ok := connected > 0 && len(probeErrors) == 0
	if connected > 0 && len(probeErrors) > 0 {
		ok = true // partial success
	}

	resp := map[string]any{
		"ok":        ok,
		"connected": connected,
		"toolCount": toolCount,
		"tools":     toolNames,
		"servers":   serverStatusList(cfg, nil, probeErrors),
	}
	if !ok && len(probeErrors) > 0 {
		for id, msg := range probeErrors {
			resp["error"] = id + ": " + msg
			break
		}
	}
	_ = dir
	writeJSON(w, http.StatusOK, resp)
}
