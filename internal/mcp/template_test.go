package mcp

import (
	"encoding/json"
	"testing"
)

// The template is what the settings editor shows when no MCP file exists. It must
// declare no servers: a seeded entry, even a disabled one, appears in the server
// list and can be enabled with one click.
func TestDefaultFileTemplateDeclaresNoServers(t *testing.T) {
	raw := DefaultFileTemplate()

	var probe struct {
		MCPServers map[string]json.RawMessage `json:"mcpServers"`
	}
	if err := json.Unmarshal([]byte(raw), &probe); err != nil {
		t.Fatalf("template is not valid JSON: %v\n%s", err, raw)
	}
	if len(probe.MCPServers) != 0 {
		t.Errorf("template declares %d server(s), want 0: %s", len(probe.MCPServers), raw)
	}

	// It also has to round-trip through the real parser, since that is what runs
	// when the user saves the editor contents unchanged.
	cfg, err := ParseRaw(raw)
	if err != nil {
		t.Fatalf("ParseRaw rejected the default template: %v", err)
	}
	if got := len(cfg.EnabledServers()); got != 0 {
		t.Errorf("default template yields %d enabled server(s), want 0", got)
	}
}
