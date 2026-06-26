package session

import (
	"database/sql"
	"fmt"
	"strings"

	"github.com/prasenjeet-symon/minicode/internal/db"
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

// DefaultMCPConfig returns defaults for a workspace directory.
func DefaultMCPConfig(directory string) *MCPConfig {
	return &MCPConfig{
		Directory: directory,
		Command:   "ogden",
		Args:      "mcp",
	}
}

// ToServerConfig converts stored config to a runtime MCP server config.
func (c *MCPConfig) ToServerConfig() mcp.ServerConfig {
	cmd := strings.TrimSpace(c.Command)
	if cmd == "" {
		cmd = "ogden"
	}
	args := strings.Fields(c.Args)
	if len(args) == 0 {
		args = []string{"mcp"}
	}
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

// GetMCPConfig returns MCP settings for a workspace directory.
func GetMCPConfig(database *db.DB, directory string) (*MCPConfig, error) {
	var enabled int
	var command, args, extraEnv string
	var updatedAt int64
	err := database.QueryRow(`
		SELECT enabled, command, args, extra_env, time_updated
		FROM mcp_config WHERE directory = ?
	`, directory).Scan(&enabled, &command, &args, &extraEnv, &updatedAt)
	if err == sql.ErrNoRows {
		return DefaultMCPConfig(directory), nil
	}
	if err != nil {
		return nil, fmt.Errorf("get mcp config: %w", err)
	}
	return &MCPConfig{
		Directory: directory,
		Enabled:   enabled != 0,
		Command:   command,
		Args:      args,
		ExtraEnv:  extraEnv,
		UpdatedAt: updatedAt,
	}, nil
}

// SetMCPConfig upserts MCP settings for a workspace directory.
func SetMCPConfig(database *db.DB, c *MCPConfig) error {
	if c.Directory == "" {
		return fmt.Errorf("mcp config directory is required")
	}
	enabled := 0
	if c.Enabled {
		enabled = 1
	}
	command := strings.TrimSpace(c.Command)
	if command == "" {
		command = "ogden"
	}
	args := strings.TrimSpace(c.Args)
	if args == "" {
		args = "mcp"
	}
	_, err := database.Exec(`
		INSERT INTO mcp_config (directory, enabled, command, args, extra_env, time_updated)
		VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT(directory) DO UPDATE SET
			enabled      = excluded.enabled,
			command      = excluded.command,
			args         = excluded.args,
			extra_env    = excluded.extra_env,
			time_updated = excluded.time_updated
	`, c.Directory, enabled, command, args, c.ExtraEnv, Now())
	if err != nil {
		return fmt.Errorf("set mcp config: %w", err)
	}
	c.Command = command
	c.Args = args
	c.UpdatedAt = Now()
	return nil
}
