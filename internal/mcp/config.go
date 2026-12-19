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
	// Instructions 是 mcp.json 中人工填写的 instructions；非空时覆盖服务器
	// initialize 返回的 instructions（见 EffectiveInstructions）。
	Instructions string
}

// EffectiveInstructions 返回实际注入系统提示词的 instructions：人工配置的
// 非空时优先（覆盖服务器返回），否则使用服务器 initialize 返回的原文。
func EffectiveInstructions(manual, fromServer string) string {
	if s := strings.TrimSpace(manual); s != "" {
		return s
	}
	return strings.TrimSpace(fromServer)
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
