package mcp

import (
	"github.com/prasenjeet-symon/minicode/internal/paths"
)

const (
	// WebsearchServerID is the legacy MCP server key used before built-in web search.
	WebsearchServerID = "websearch"
)

// RemoveGlobalWebsearch deletes the legacy websearch MCP entry from the global config.
// Built-in web search no longer spawns an external MCP process.
func RemoveGlobalWebsearch() error {
	path := paths.GlobalMCPConfigPath()
	cfg, err := LoadFile(path)
	if err != nil {
		return err
	}
	if cfg.MCPServers == nil {
		return nil
	}
	if _, ok := cfg.MCPServers[WebsearchServerID]; !ok {
		return nil
	}
	delete(cfg.MCPServers, WebsearchServerID)
	return SaveFile(path, cfg)
}
