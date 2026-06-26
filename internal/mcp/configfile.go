package mcp

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// FileConfig follows the Cursor / Claude Desktop MCP JSON format.
type FileConfig struct {
	MCPServers map[string]ServerEntry `json:"mcpServers"`
}

// ServerEntry describes one stdio MCP server.
type ServerEntry struct {
	Command  string            `json:"command"`
	Args     []string          `json:"args,omitempty"`
	Env      map[string]string `json:"env,omitempty"`
	Disabled bool              `json:"disabled,omitempty"`
}

// ResolvedServer is a named, enabled server ready to connect.
type ResolvedServer struct {
	ID     string
	Config ServerConfig
}

// DefaultFileTemplate returns an empty Cursor-style config with a commented example shape.
func DefaultFileTemplate(workspace string) string {
	ws := strings.ReplaceAll(workspace, `\`, `/`)
	if ws == "" {
		ws = "YOUR_PROJECT_PATH"
	}
	return fmt.Sprintf(`{
  "mcpServers": {
    "filesystem": {
      "command": "npx",
      "args": ["-y", "@modelcontextprotocol/server-filesystem", "%s"],
      "disabled": true
    }
  }
}
`, ws)
}

// LoadFile reads and parses an MCP config file. Missing file returns empty config.
func LoadFile(path string) (*FileConfig, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return &FileConfig{MCPServers: map[string]ServerEntry{}}, nil
		}
		return nil, fmt.Errorf("read mcp config %s: %w", path, err)
	}
	if len(strings.TrimSpace(string(data))) == 0 {
		return &FileConfig{MCPServers: map[string]ServerEntry{}}, nil
	}
	var cfg FileConfig
	if err := json.Unmarshal(data, &cfg); err != nil {
		return nil, fmt.Errorf("parse mcp config %s: %w", path, err)
	}
	if cfg.MCPServers == nil {
		cfg.MCPServers = map[string]ServerEntry{}
	}
	cfg.StripInvalidServers()
	return &cfg, nil
}

// StripInvalidServers removes entries with an empty id or missing command.
// Returns true if anything was removed.
func (c *FileConfig) StripInvalidServers() bool {
	if c == nil || len(c.MCPServers) == 0 {
		return false
	}
	changed := false
	for id, entry := range c.MCPServers {
		if strings.TrimSpace(id) == "" || strings.TrimSpace(entry.Command) == "" {
			delete(c.MCPServers, id)
			changed = true
		}
	}
	return changed
}

// SaveFile writes config atomically.
func SaveFile(path string, cfg *FileConfig) error {
	if cfg.MCPServers == nil {
		cfg.MCPServers = map[string]ServerEntry{}
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal mcp config: %w", err)
	}
	data = append(data, '\n')
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("create mcp config dir: %w", err)
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return fmt.Errorf("write mcp config: %w", err)
	}
	if err := os.Rename(tmp, path); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("rename mcp config: %w", err)
	}
	return nil
}

// MergeConfigs merges global then project (project overrides same server id).
func MergeConfigs(global, project *FileConfig) *FileConfig {
	out := &FileConfig{MCPServers: map[string]ServerEntry{}}
	if global != nil {
		for id, e := range global.MCPServers {
			out.MCPServers[id] = e
		}
	}
	if project != nil {
		for id, e := range project.MCPServers {
			out.MCPServers[id] = e
		}
	}
	return out
}

// EnabledServers returns connectable servers from merged config.
func (c *FileConfig) EnabledServers() []ResolvedServer {
	if c == nil || len(c.MCPServers) == 0 {
		return nil
	}
	ids := make([]string, 0, len(c.MCPServers))
	for id := range c.MCPServers {
		ids = append(ids, id)
	}
	// stable order
	for i := 0; i < len(ids); i++ {
		for j := i + 1; j < len(ids); j++ {
			if ids[j] < ids[i] {
				ids[i], ids[j] = ids[j], ids[i]
			}
		}
	}
	var out []ResolvedServer
	for _, id := range ids {
		entry := c.MCPServers[id]
		if entry.Disabled || strings.TrimSpace(entry.Command) == "" {
			continue
		}
		out = append(out, ResolvedServer{
			ID:     id,
			Config: entryToServerConfig(entry),
		})
	}
	return out
}

func entryToServerConfig(e ServerEntry) ServerConfig {
	var env []string
	for k, v := range e.Env {
		env = append(env, k+"="+v)
	}
	return ServerConfig{
		Command: strings.TrimSpace(e.Command),
		Args:    append([]string(nil), e.Args...),
		Env:     env,
	}
}

// ParseRaw parses JSON text into FileConfig.
func ParseRaw(raw string) (*FileConfig, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return &FileConfig{MCPServers: map[string]ServerEntry{}}, nil
	}
	var cfg FileConfig
	if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
		return nil, fmt.Errorf("invalid JSON: %w", err)
	}
	if cfg.MCPServers == nil {
		cfg.MCPServers = map[string]ServerEntry{}
	}
	cfg.StripInvalidServers()
	return &cfg, nil
}

// FormatRaw pretty-prints config JSON.
func FormatRaw(cfg *FileConfig) (string, error) {
	if cfg.MCPServers == nil {
		cfg.MCPServers = map[string]ServerEntry{}
	}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return "", err
	}
	return string(append(data, '\n')), nil
}

// SanitizeAutoDisable marks servers disabled when their command cannot be resolved.
// Returns true if any entry was changed.
func SanitizeAutoDisable(cfg *FileConfig) bool {
	if cfg == nil || len(cfg.MCPServers) == 0 {
		return false
	}
	changed := false
	for id, entry := range cfg.MCPServers {
		if entry.Disabled || strings.TrimSpace(entry.Command) == "" {
			continue
		}
		if _, err := ResolveCommand(entry.Command); err != nil {
			entry.Disabled = true
			cfg.MCPServers[id] = entry
			changed = true
		}
	}
	return changed
}

// LegacySingleToFile converts old DB single-server config to file format.
func LegacySingleToFile(command, args, extraEnv string) *FileConfig {
	entry := ServerEntry{
		Command: strings.TrimSpace(command),
		Args:    strings.Fields(args),
	}
	if entry.Command == "" {
		entry.Command = "ogden"
	}
	if len(entry.Args) == 0 {
		entry.Args = []string{"mcp"}
	}
	entry.Env = map[string]string{}
	for _, line := range strings.Split(extraEnv, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if k, v, ok := strings.Cut(line, "="); ok {
			entry.Env[strings.TrimSpace(k)] = strings.TrimSpace(v)
		}
	}
	// Migrated legacy entries start disabled until the user fixes the command path.
	entry.Disabled = true
	return &FileConfig{
		MCPServers: map[string]ServerEntry{
			"default": entry,
		},
	}
}
