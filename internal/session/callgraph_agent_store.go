package session

// CallGraphAgentConfig holds the global toggle for callgraph agent instructions.
//
// DEPRECATED: callgraph_agent_config table has been dropped (058_deprecated_tables.sql).
// The toggle has been removed; callgraph agent instructions are always enabled.
// This struct is kept for backward compatibility with the API endpoint.
type CallGraphAgentConfig struct {
	Enabled bool `json:"enabled"`
}
