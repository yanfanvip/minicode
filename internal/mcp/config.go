package mcp

import (
	"os"
	"strings"
)

// ServerConfig defines how to connect to an MCP server at runtime.
type ServerConfig struct {
	Transport string
	Command   string
	Args      []string
	Env       []string
	URL       string
	Headers   map[string]string
}

// IsRemote reports whether this config uses HTTP/SSE transport.
func (c ServerConfig) IsRemote() bool {
	return c.Transport != "" && c.Transport != TransportStdio
}

// ConfigFromEnv builds ServerConfig from MINICODE_MCP_* environment variables.
func ConfigFromEnv() ServerConfig {
	cfg := ServerConfig{
		Transport: TransportStdio,
		Command:   "ogden",
		Args:      []string{"mcp"},
	}

	if v := os.Getenv("MINICODE_MCP_COMMAND"); v != "" {
		cfg.Command = v
	}
	if v := os.Getenv("MINICODE_MCP_ARGS"); v != "" {
		cfg.Args = strings.Fields(v)
	}
	if v := os.Getenv("MINICODE_MCP_ENV"); v != "" {
		cfg.Env = strings.Fields(v)
	}

	return cfg
}
