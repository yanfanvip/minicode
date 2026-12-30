package server

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"os"
	"os/exec"
	"sort"
	"strings"
	"time"

	"github.com/prasenjeet-symon/minicode/internal/paths"
	"github.com/prasenjeet-symon/minicode/internal/provider"
	"github.com/prasenjeet-symon/minicode/internal/session"
)

func (s *Server) handlePath(w http.ResponseWriter, r *http.Request) {
	home, _ := os.UserHomeDir()
	dir := s.resolveDir(r)
	resp := map[string]string{
		"home":      home,
		"directory": dir,
		"state":     paths.StateRoot(dir),
	}
	if d := paths.DataDir(); d != "" {
		resp["dataDir"] = d
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleAgents(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, []map[string]string{
		{"id": "chat", "name": "Chat", "description": "Conversational assistant without tools"},
		{"id": "build", "name": "Agent", "description": "Full-access coding agent"},
		{"id": "plan", "name": "Plan", "description": "Planning agent — reads and understands code, plans changes but never writes"},
	})
}

func (s *Server) handleMode(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{
		"mode": string(s.mode),
	})
}

func (s *Server) handleModels(w http.ResponseWriter, r *http.Request) {
	prefs, _ := session.GetModelPreferences(s.globalDB)
	prefMap := make(map[string]*session.ModelPreference)
	for _, p := range prefs {
		prefMap[p.ID] = p
	}

	availableProviders := make(map[string]bool)
	for _, id := range s.registry.List() {
		availableProviders[id] = true
	}

	providerTypes := make(map[string]string)
	if cfgs, err := session.GetAllProviderConfigs(s.globalDB); err == nil {
		for _, c := range cfgs {
			providerTypes[c.ProviderID] = c.ProviderType
		}
	}

	type ModelEntry struct {
		ID                    string         `json:"id"`
		Name                  string         `json:"name"`
		ProviderID            string         `json:"providerId"`
		ProviderType          string         `json:"providerType,omitempty"`
		Default               bool           `json:"default"`
		Enabled               bool           `json:"enabled"`
		IsCustom              bool           `json:"isCustom"`
		InputPricePerM        float64        `json:"inputPricePerM"`
		OutputPricePerM       float64        `json:"outputPricePerM"`
		SupportsImages        bool           `json:"supportsImages"`
		ProviderAvailable     bool           `json:"providerAvailable"`
		RequestParams         map[string]any `json:"requestParams,omitempty"`
		ContextWindowTokens   int            `json:"contextWindowTokens,omitempty"`
		ContextWindowSource   string         `json:"contextWindowSource,omitempty"`
		ContextWindowProbedAt int64          `json:"contextWindowProbedAt,omitempty"`
	}

	byID := make(map[string]ModelEntry)

	addEntry := func(m provider.ModelInfo, isCustom bool) {
		if m.ID == "_configure" {
			return
		}
		defaultEnabled := m.ActiveByDefault
		if pref, ok := prefMap[m.ID]; ok {
			defaultEnabled = pref.Enabled
		}
		supportsImages := m.SupportsImages
		windowTokens := m.ContextWindowTokens
		windowSource := m.ContextWindowSource
		windowProbedAt := m.ContextWindowProbedAt
		if cap, ok, err := session.GetModelCapability(s.globalDB, m.ID); err == nil && ok {
			supportsImages = cap.SupportsImages
			if cap.ContextWindowTokens > 0 && (windowTokens == 0 || cap.ContextWindowSource == provider.ContextWindowSourceProvider) {
				// Keep freshest provider probe when available.
				if cap.ContextWindowProbedAt >= windowProbedAt {
					windowTokens = cap.ContextWindowTokens
					windowSource = cap.ContextWindowSource
					windowProbedAt = cap.ContextWindowProbedAt
				}
			}
		}
		if pref, ok := prefMap[m.ID]; ok && pref.ContextWindowTokens > 0 {
			windowTokens = pref.ContextWindowTokens
			windowSource = provider.ContextWindowSourceOverride
		}
		if windowTokens == 0 {
			res := provider.ResolveContextWindow(provider.ResolveContextWindowInput{
				ModelID:      m.ID,
				ProviderID:   m.ProviderID,
				CatalogExact: provider.CatalogExactContextWindow(m.ID),
			})
			windowTokens = res.Tokens
			windowSource = res.Source
		}
		entry := ModelEntry{
			ID:                    m.ID,
			Name:                  m.Name,
			ProviderID:            m.ProviderID,
			ProviderType:          providerTypes[m.ProviderID],
			Default:               m.Default,
			Enabled:               defaultEnabled && availableProviders[m.ProviderID],
			IsCustom:              isCustom,
			InputPricePerM:        m.InputPricePerM,
			OutputPricePerM:       m.OutputPricePerM,
			SupportsImages:        supportsImages,
			ProviderAvailable:     availableProviders[m.ProviderID],
			ContextWindowTokens:   windowTokens,
			ContextWindowSource:   windowSource,
			ContextWindowProbedAt: windowProbedAt,
		}
		if pref, ok := prefMap[m.ID]; ok && len(pref.RequestParams) > 0 {
			entry.RequestParams = pref.RequestParams
		}
		byID[m.ID] = entry
	}

	// Live models from registered custom providers (dynamic lists).
	for _, m := range s.registry.ListModels() {
		addEntry(m, false)
	}

	for _, p := range prefs {
		if !p.IsCustom {
			continue
		}
		if !availableProviders[p.ProviderID] && !p.Enabled {
			continue
		}
		entry := ModelEntry{
			ID:                p.ID,
			Name:              p.DisplayName,
			ProviderID:        p.ProviderID,
			ProviderType:      providerTypes[p.ProviderID],
			Default:           false,
			Enabled:           p.Enabled && availableProviders[p.ProviderID],
			IsCustom:          true,
			ProviderAvailable: availableProviders[p.ProviderID],
		}
		if len(p.RequestParams) > 0 {
			entry.RequestParams = p.RequestParams
		}
		byID[p.ID] = entry
	}

	result := make([]ModelEntry, 0, len(byID))
	for _, e := range byID {
		result = append(result, e)
	}
	// Map iteration order is randomized per call; without a stable sort the
	// list reshuffles on every /models response (e.g. toggling a model off).
	sort.Slice(result, func(i, j int) bool {
		if a, b := result[i].ProviderID, result[j].ProviderID; a != b {
			return a < b
		}
		if a, b := result[i].Name, result[j].Name; a != b {
			return a < b
		}
		return result[i].ID < result[j].ID
	})
	if result == nil {
		result = []ModelEntry{}
	}
	writeJSON(w, http.StatusOK, result)
}

func (s *Server) configPayload() map[string]any {
	memCfg, memCfgErr := session.GetMemoryConfig(s.globalDB)
	// Memory is always forced on in config; the runtime state reflects whether
	// the embedding provider could actually be initialized (e.g. local model
	// downloaded). If embedding is unavailable, memory is reported off.
	memoryEnabled := s.memoryRuntimeEnabled()
	memoryProvider := ""
	memoryEmbedModel := ""
	if memoryEnabled {
		memoryProvider = memCfg.EmbedProviderID
		memoryEmbedModel = memCfg.EmbedModel
		if memoryProvider == "" {
			memoryProvider = provider.LocalEmbedderProvider
		}
		if memoryEmbedModel == "" && memoryProvider == provider.LocalEmbedderProvider {
			memoryEmbedModel = provider.EmbedModelID
		}
	}
	_ = memCfg
	_ = memCfgErr
	mcpEnabled, mcpToolCount, mcpProvider := false, 0, ""
	if s.mcpManager != nil {
		mcpEnabled, mcpToolCount, mcpProvider = s.mcpManager.Status(s.dir)
	}
	searchEnabled := s.webSearchEnabled(s.globalDB)
	searchRunning := searchEnabled && s.webSearchConnected(context.Background(), s.dir)
	return map[string]any{
		"directory":        s.dir,
		"port":             s.port,
		"listenType":       string(s.listenType),
		"webRoot":          s.webRoot,
		"socketPath":       s.socketPath,
		"stateDir":         paths.StateRoot(s.dir),
		"dataDir":          paths.DataDir(),
		"memoryEnabled":    memoryEnabled,
		"memoryProvider":   memoryProvider,
		"memoryEmbedModel": memoryEmbedModel,
		"mcpEnabled":       mcpEnabled,
		"mcpProvider":      mcpProvider,
		"mcpToolCount":     mcpToolCount,
		"searchEnabled":    searchEnabled,
		"searchRunning":    searchRunning,
	}
}

func (s *Server) handleConfig(w http.ResponseWriter, r *http.Request) {
	payload := s.configPayload()
	payload["directory"] = s.resolveDir(r)
	writeJSON(w, http.StatusOK, payload)
}

func (s *Server) handleGetHistoryConfig(w http.ResponseWriter, r *http.Request) {
	cfg, err := session.GetHistoryConfig(s.globalDB)
	if err != nil {
		http.Error(w, "failed to read history config", http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, cfg)
}

func (s *Server) handleSetHistoryConfig(w http.ResponseWriter, r *http.Request) {
	var incoming session.HistoryConfig
	if err := json.NewDecoder(r.Body).Decode(&incoming); err != nil {
		http.Error(w, "invalid request body", http.StatusBadRequest)
		return
	}
	if err := session.SetHistoryConfig(s.globalDB, &incoming); err != nil {
		http.Error(w, "failed to save history config", http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, &incoming)
}

func (s *Server) handleGetSummarizerConfig(w http.ResponseWriter, r *http.Request) {
	cfg, err := session.GetSummarizerConfig(s.globalDB)
	if err != nil {
		http.Error(w, "failed to read summarizer config", http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, cfg)
}

func (s *Server) handleSetSummarizerConfig(w http.ResponseWriter, r *http.Request) {
	var incoming session.SummarizerConfig
	if err := json.NewDecoder(r.Body).Decode(&incoming); err != nil {
		http.Error(w, "invalid request body", http.StatusBadRequest)
		return
	}
	if err := session.SetSummarizerConfig(s.globalDB, &incoming); err != nil {
		http.Error(w, "failed to save summarizer config", http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, &incoming)
}

func (s *Server) handleGetMemoryConfig(w http.ResponseWriter, r *http.Request) {
	cfg, err := session.GetMemoryConfig(s.globalDB)
	if err != nil {
		http.Error(w, "failed to read memory config", http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, session.MaskedMemoryConfig(cfg))
}

func (s *Server) handleSetMemoryConfig(w http.ResponseWriter, r *http.Request) {
	existing, _ := session.GetMemoryConfig(s.globalDB)

	var incoming session.MemoryConfig
	if err := json.NewDecoder(r.Body).Decode(&incoming); err != nil {
		http.Error(w, "invalid request body", http.StatusBadRequest)
		return
	}

	if incoming.EmbedAPIKey == "__SET__" {
		if existing != nil {
			incoming.EmbedAPIKey = existing.EmbedAPIKey
		} else {
			incoming.EmbedAPIKey = ""
		}
	} else if incoming.EmbedAPIKey == "" && existing != nil {
		incoming.EmbedAPIKey = existing.EmbedAPIKey
	}
	incoming.Enabled = true // memory is always forced on

	embedChanged := existing != nil &&
		(existing.EmbedProviderID != incoming.EmbedProviderID || existing.EmbedModel != incoming.EmbedModel)

	if err := session.SetMemoryConfig(s.globalDB, &incoming); err != nil {
		http.Error(w, "failed to save memory config", http.StatusInternalServerError)
		return
	}

	s.applyAgenticMemory(&incoming)

	if embedChanged && s.pool != nil {
		go func() {
			ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
			defer cancel()
			if err := s.pool.refreshAllMemories(ctx); err != nil {
				slog.Warn("reindex embeddings after provider change", "err", err)
			} else {
				slog.Info("reindexed embeddings after provider/model change")
			}
		}()
	}

	writeJSON(w, http.StatusOK, session.MaskedMemoryConfig(&incoming))
}

func (s *Server) handleGetCallGraphAgentConfig(w http.ResponseWriter, r *http.Request) {
	// CallGraph agent instructions are always enabled; the toggle has been removed.
	writeJSON(w, http.StatusOK, &session.CallGraphAgentConfig{Enabled: true})
}

func (s *Server) handleSetCallGraphAgentConfig(w http.ResponseWriter, r *http.Request) {
	// No-op: the callgraph agent toggle has been removed. Always return enabled.
	writeJSON(w, http.StatusOK, &session.CallGraphAgentConfig{Enabled: true})
}

func (s *Server) handleGetSearchConfig(w http.ResponseWriter, r *http.Request) {
	cfg, err := session.GetSearchConfig(s.globalDB)
	if err != nil {
		http.Error(w, "failed to read search config", http.StatusInternalServerError)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"enabled":        cfg.Enabled,
		"useRealProfile": cfg.UseRealProfile,
		"updatedAt":      cfg.UpdatedAt,
		"connected":      s.webSearchConnected(r.Context(), s.resolveDir(r)),
	})
}

func (s *Server) handleSetSearchConfig(w http.ResponseWriter, r *http.Request) {
	var incoming session.SearchConfig
	if err := json.NewDecoder(r.Body).Decode(&incoming); err != nil {
		http.Error(w, "invalid request body", http.StatusBadRequest)
		return
	}
	if err := session.SetSearchConfig(s.globalDB, &incoming); err != nil {
		http.Error(w, "failed to save search config", http.StatusInternalServerError)
		return
	}
	dir := s.resolveDir(r)
	if err := s.applyWebSearchConfig(r.Context(), dir, incoming.Enabled); err != nil {
		slog.Warn("apply web search mcp config", "err", err)
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"enabled":        incoming.Enabled,
		"useRealProfile": incoming.UseRealProfile,
		"updatedAt":      session.Now(),
		"connected":      s.webSearchConnected(r.Context(), dir),
	})
}

func (s *Server) handleModelsRefresh(w http.ResponseWriter, r *http.Request) {
	s.registry.RefreshModels()
	// Persist freshly probed context windows without clearing prior values on failure.
	now := session.Now()
	for _, m := range s.registry.ListModels() {
		if m.ContextWindowTokens <= 0 || m.ContextWindowSource != provider.ContextWindowSourceProvider {
			continue
		}
		existing, found, err := session.GetModelCapability(s.globalDB, m.ID)
		if err != nil {
			continue
		}
		cap := &session.ModelCapability{
			ModelID:               m.ID,
			SupportsImages:        m.SupportsImages,
			ProbedAt:              now,
			ContextWindowTokens:   m.ContextWindowTokens,
			ContextWindowSource:   m.ContextWindowSource,
			ContextWindowProbedAt: m.ContextWindowProbedAt,
		}
		if cap.ContextWindowProbedAt == 0 {
			cap.ContextWindowProbedAt = now
		}
		if found {
			cap.SupportsImages = existing.SupportsImages
			if existing.ProbedAt > 0 {
				cap.ProbedAt = existing.ProbedAt
			}
		}
		_ = session.SetModelCapability(s.globalDB, cap)
	}
	s.handleModels(w, r)
}

func (s *Server) handleVCS(w http.ResponseWriter, r *http.Request) {
	dir := s.resolveDir(r)
	branch := getCurrentBranch(dir)
	isGitRepo := branch != ""
	hasRemote := isGitRepo && gitHasRemote(dir)
	ghInstalled := commandExists("gh")
	writeJSON(w, http.StatusOK, map[string]any{
		"branch":      branch,
		"isGitRepo":   isGitRepo,
		"hasRemote":   hasRemote,
		"ghInstalled": ghInstalled,
	})
}

func getCurrentBranch(dir string) string {
	out, err := execInDir(dir, "git", "rev-parse", "--abbrev-ref", "HEAD")
	if err != nil {
		return ""
	}
	return out
}

func gitHasRemote(dir string) bool {
	out, err := execInDir(dir, "git", "remote")
	return err == nil && len(strings.TrimSpace(out)) > 0
}

func commandExists(name string) bool {
	_, err := exec.LookPath(name)
	return err == nil
}

func execInDir(dir string, name string, args ...string) (string, error) {
	cmd := exec.Command(name, args...) //nolint:gosec
	cmd.Dir = dir
	out, err := cmd.Output()
	if err != nil {
		return "", err
	}
	result := string(out)
	if len(result) > 0 && result[len(result)-1] == '\n' {
		result = result[:len(result)-1]
	}
	return result, nil
}
