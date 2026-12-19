package mcp

import (
	"net/url"
	"strings"
)

const (
	TransportStdio = "stdio"
	TransportSSE   = "sse"
	TransportHTTP  = "http"
	TransportAuto  = "auto"
)

// ServerEntry describes one MCP server (stdio or remote).
type ServerEntry struct {
	Type     string            `json:"type,omitempty"` // stdio | sse | http (Cursor-compatible)
	Command  string            `json:"command,omitempty"`
	Args     []string          `json:"args,omitempty"`
	Env      map[string]string `json:"env,omitempty"`
	URL      string            `json:"url,omitempty"`
	Headers  map[string]string `json:"headers,omitempty"`
	// Instructions 是人工填写的服务器使用说明（主要是 stdio 服务器不返回
	// initialize instructions 时使用）。非空时覆盖服务器返回的 instructions
	// 并注入系统提示词。
	Instructions string `json:"instructions,omitempty"`
	Disabled     bool   `json:"disabled,omitempty"`
}

// TransportKind returns the normalized transport for this entry.
func (e ServerEntry) TransportKind() string {
	if strings.TrimSpace(e.URL) != "" {
		switch strings.ToLower(strings.TrimSpace(e.Type)) {
		case "sse":
			return TransportSSE
		case "http", "streamable-http", "streamable_http":
			return TransportHTTP
		default:
			return TransportAuto
		}
	}
	return TransportStdio
}

// Valid reports whether the entry has enough fields to connect.
func (e ServerEntry) Valid() bool {
	switch e.TransportKind() {
	case TransportStdio:
		return strings.TrimSpace(e.Command) != ""
	default:
		u := strings.TrimSpace(e.URL)
		if u == "" {
			return false
		}
		parsed, err := url.Parse(u)
		return err == nil && parsed.Scheme != "" && parsed.Host != ""
	}
}
