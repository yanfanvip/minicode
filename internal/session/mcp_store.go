package session

import (
	"strings"

	"github.com/prasenjeet-symon/minicode/internal/mcp"
)

// MCPConfig holds per-workspace MCP server settings.
type MCPConfig struct {
	Directory string `json:"directory"`
	Enabled   bool   `json:"enabled"`
	Command   string `json:"command"`
	Args      string `json:"args"`     // space-separated CLI args
	ExtraEnv  string `json:"extraEnv"` // newline-separated KEY=value pairs
	UpdatedAt int64  `json:"updatedAt"`
}

// DefaultMCPConfig returns defaults for a workspace directory: no server at all.
// A default command would be a server the user never configured.
func DefaultMCPConfig(directory string) *MCPConfig {
	return &MCPConfig{Directory: directory}
}

// ToServerConfig converts stored config to a runtime MCP server config. A config
// with no command yields no command; callers must not launch it.
func (c *MCPConfig) ToServerConfig() mcp.ServerConfig {
	cmd := strings.TrimSpace(c.Command)
	args := strings.Fields(c.Args)
	var env []string
	for _, line := range strings.Split(c.ExtraEnv, "\n") {
		line = strings.TrimSpace(line)
		if line != "" {
			env = append(env, line)
		}
	}
	return mcp.ServerConfig{
		Command: cmd,
		Args:    args,
		Env:     env,
	}
}

// DEPRECATED: mcp_config table has been dropped (058_deprecated_tables.sql).
// MCP config is now stored in JSON files (mcp.json), managed by mcp_manager.go.
// GetMCPConfig and SetMCPConfig functions have been removed.
