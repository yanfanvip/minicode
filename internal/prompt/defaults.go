// Package prompt holds built-in Agent/Memory markdown defaults and copy templates.
package prompt

import _ "embed"

// DefaultAgentMD is the built-in AGENT rules used when the workspace has no AGENT.md.
//
//go:embed AGENT.md
var DefaultAgentMD string

const (
	DefaultAgentMDPath = "internal/prompt/AGENT.md"
	AgentExamplePath   = "internal/prompt/AGENT.example.md"
	MemoryExamplePath  = "internal/prompt/MEMORY.example.md"
)
