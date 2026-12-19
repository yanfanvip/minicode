package server

import (
	"context"
	"encoding/json"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/prasenjeet-symon/minicode/internal/mcp"
)

// probeTimeout bounds an explicit "test connection" run (npx first downloads can be slow).
const probeTimeout = 90 * time.Second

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
	// Status comes from the catalog — reading the settings page must not dial
	// every configured server (a dead/hanging server would block the page).
	connected, toolCount, summary := s.mcpManager.Status(dir)
	catalog := mcp.LoadCatalog(mcp.CatalogPath())
	live := s.mcpManager.ConnectedSet()

	writeJSON(w, http.StatusOK, map[string]any{
		"directory":        dir,
		"configPath":       projectPath,
		"globalConfigPath": globalPath,
		"raw":              raw,
		"connected":        connected,
		"toolCount":        toolCount,
		"activeCommand":    summary,
		"servers":          serverStatusList(merged, catalog, live, nil),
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

	// Remember the previously configured servers so we know which ones are new
	// or changed after the save.
	oldCfg, _ := s.mcpManager.LoadConfig()
	oldServers := oldCfg.EnabledServers()

	if _, err := s.mcpManager.SaveRawConfig(dir, body.Raw); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}

	// Saving reloads the config (removed servers are pruned from the catalog,
	// changed ones drop their live connection); connections stay lazy. Only the
	// servers that were added or whose connection config changed pull their tool
	// list again — unchanged servers keep the cached catalog as is.
	reloadErr := s.mcpManager.Reload(r.Context(), dir)

	merged, err := s.mcpManager.LoadConfig()
	if err != nil {
		http.Error(w, "failed to load mcp config: "+err.Error(), http.StatusInternalServerError)
		return
	}
	configPath, _ := s.mcpManager.ConfigPaths(dir)

	changed := mcp.ChangedServers(oldServers, merged.EnabledServers())
	var probeErrors map[string]string
	if len(changed) > 0 {
		ctx, cancel := context.WithTimeout(r.Context(), probeTimeout)
		probeErrors = s.mcpManager.Probe(ctx, changed)
		cancel()
	}

	connected, toolCount, summary := s.mcpManager.Status(dir)
	catalog := mcp.LoadCatalog(mcp.CatalogPath())
	live := s.mcpManager.ConnectedSet()

	resp := map[string]any{
		"directory":     dir,
		"configPath":    configPath,
		"raw":           body.Raw,
		"connected":     connected,
		"toolCount":     toolCount,
		"activeCommand": summary,
		"servers":       serverStatusList(merged, catalog, live, probeErrors),
	}
	if reloadErr != nil {
		resp["error"] = reloadErr.Error()
	}
	writeJSON(w, http.StatusOK, resp)
}

// handleRefreshMCPConfig is the settings page "update" action: connect to every
// enabled server once, pull the latest instructions/tool list into the catalog
// (persisted to disk) and close the connections again. It never saves or
// modifies mcp.json — the catalog is the only thing refreshed.
func (s *Server) handleRefreshMCPConfig(w http.ResponseWriter, r *http.Request) {
	if s.mcpManager == nil {
		http.Error(w, "mcp manager unavailable", http.StatusInternalServerError)
		return
	}

	merged, err := s.mcpManager.LoadConfig()
	if err != nil {
		http.Error(w, "failed to load mcp config: "+err.Error(), http.StatusInternalServerError)
		return
	}
	// body 可选 {"serverID":"..."}：只刷新该服务器；省略则刷新全部启用服务器。
	var body struct {
		ServerID string `json:"serverID"`
	}
	_ = json.NewDecoder(r.Body).Decode(&body)
	enabled := merged.EnabledServers()
	if id := strings.TrimSpace(body.ServerID); id != "" {
		filtered := make([]mcp.ResolvedServer, 0, 1)
		for _, srv := range enabled {
			if srv.ID == id {
				filtered = append(filtered, srv)
			}
		}
		if len(filtered) == 0 {
			http.Error(w, "unknown or disabled MCP server: "+id, http.StatusBadRequest)
			return
		}
		enabled = filtered
	}

	var probeErrors map[string]string
	if len(enabled) > 0 {
		ctx, cancel := context.WithTimeout(r.Context(), probeTimeout)
		probeErrors = s.mcpManager.Probe(ctx, enabled)
		cancel()
	}
	catalog := s.mcpManager.Catalog()
	toolNames := catalogToolNames(catalog, enabled)
	connected := len(enabled) - len(probeErrors)
	if connected < 0 {
		connected = 0
	}
	ok := len(enabled) == 0 || connected > 0

	resp := map[string]any{
		"ok":        ok,
		"connected": connected,
		"toolCount": len(toolNames),
		"tools":     toolNames,
		"servers":   serverStatusList(merged, catalog, s.mcpManager.ConnectedSet(), probeErrors),
	}
	if !ok && len(probeErrors) > 0 {
		for id, msg := range probeErrors {
			resp["error"] = id + ": " + msg
			break
		}
	}
	writeJSON(w, http.StatusOK, resp)
}

func (s *Server) handleValidateMCPConfig(w http.ResponseWriter, r *http.Request) {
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
			"servers":   serverStatusList(cfg, nil, nil, nil),
		})
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), probeTimeout)
	defer cancel()

	// Explicit probe: this is the one place that really connects, and the
	// catalog is refreshed so later prompts know the instructions/tool list
	// without connecting again. The raw config is NOT saved here — validation
	// must stay side-effect free apart from the catalog cache.
	if s.mcpManager != nil {
		probeErrors := s.mcpManager.Probe(ctx, enabled)
		catalog := s.mcpManager.Catalog()
		toolNames := catalogToolNames(catalog, enabled)
		connected := len(enabled) - len(probeErrors)
		if connected < 0 {
			connected = 0
		}
		ok := connected > 0
		resp := map[string]any{
			"ok":        ok,
			"connected": connected,
			"toolCount": len(toolNames),
			"tools":     toolNames,
			"servers":   serverStatusList(cfg, catalog, nil, probeErrors),
		}
		if !ok && len(probeErrors) > 0 {
			for id, msg := range probeErrors {
				resp["error"] = id + ": " + msg
				break
			}
		}
		writeJSON(w, http.StatusOK, resp)
		return
	}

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
		"servers":   serverStatusList(cfg, nil, nil, probeErrors),
	}
	if !ok && len(probeErrors) > 0 {
		for id, msg := range probeErrors {
			resp["error"] = id + ": " + msg
			break
		}
	}
	writeJSON(w, http.StatusOK, resp)
}

// catalogToolNames lists "server__tool" names from the catalog for the given servers.
func catalogToolNames(catalog *mcp.Catalog, servers []mcp.ResolvedServer) []string {
	if catalog == nil {
		return nil
	}
	var out []string
	for _, s := range servers {
		cached := catalog.Server(s.ID)
		if cached == nil {
			continue
		}
		for _, name := range cached.ToolNames() {
			out = append(out, mcp.QualifyToolName(s.ID, name))
		}
	}
	sort.Strings(out)
	return out
}

// probeMCPFile connects to every enabled server once to verify them and closes
// again. Only used when no manager is available (legacy env-only setups).
func probeMCPFile(ctx context.Context, cfg *mcp.FileConfig) (connected int, toolCount int, toolNames []string, errors map[string]string) {
	errors = map[string]string{}
	for _, s := range cfg.EnabledServers() {
		prepared, err := mcp.PrepareServerConfig(s.Config)
		if err != nil {
			errors[s.ID] = err.Error()
			continue
		}
		client, err := mcp.NewClient(ctx, prepared)
		if err != nil {
			errors[s.ID] = err.Error()
			continue
		}
		connected++
		for name := range client.Tools() {
			toolNames = append(toolNames, mcp.QualifyToolName(s.ID, name))
		}
		_ = client.Close()
	}
	toolCount = len(toolNames)
	return connected, toolCount, toolNames, errors
}

// serverStatusList renders the per-server status rows. Connection state is
// live; the tool count comes from the catalog so it survives disconnects.
func serverStatusList(merged *mcp.FileConfig, catalog *mcp.Catalog, live map[string]bool, probeErrors map[string]string) []map[string]any {
	if merged == nil {
		return nil
	}
	ids := make([]string, 0, len(merged.MCPServers))
	for id := range merged.MCPServers {
		ids = append(ids, id)
	}
	sort.Strings(ids)

	var out []map[string]any
	for _, id := range ids {
		entry := merged.MCPServers[id]
		if strings.TrimSpace(id) == "" {
			continue
		}
		cached := catalog.Server(id)
		toolCount := 0
		var toolNames []string
		serverInstructions := ""
		lastError := ""
		if cached != nil {
			toolCount = cached.ToolCount()
			toolNames = cached.ToolNames()
			serverInstructions = cached.Instructions
			lastError = cached.LastError
		}
		// instructions 是实际生效（注入系统提示词）的内容：人工配置优先，
		// 否则用服务器 initialize 返回的。
		instructions := mcp.EffectiveInstructions(entry.Instructions, serverInstructions)
		item := map[string]any{
			"id":                 id,
			"transport":          entry.TransportKind(),
			"command":            entry.Command,
			"args":               entry.Args,
			"env":                entry.Env,
			"url":                entry.URL,
			"headers":            entry.Headers,
			"type":               entry.Type,
			"disabled":           entry.Disabled,
			"toolCount":          toolCount,
			"tools":              toolNames,
			"instructions":       truncateMCPInstructions(instructions),
			"manualInstructions": entry.Instructions,
			"serverInstructions": truncateMCPInstructions(serverInstructions),
			"cached":             cached != nil,
			"connected":          !entry.Disabled && live[id],
		}
		if lastError != "" {
			item["error"] = lastError
		}
		if errMsg, ok := probeErrors[id]; ok {
			item["error"] = errMsg
		}
		out = append(out, item)
	}
	return out
}

// truncateMCPInstructions caps the instructions echoed to the settings page.
func truncateMCPInstructions(s string) string {
	const max = 4000
	if len(s) <= max {
		return s
	}
	return s[:max] + "…（已截断）"
}
