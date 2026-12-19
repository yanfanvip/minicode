package agent

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/prasenjeet-symon/minicode/internal/mcp"
)

// TestMCPServersPromptInjectsInstructionsOnly 验证新语义：系统提示词只带服务器
// 清单与 instructions，不再逐条列出 MCP 工具与参数 schema（真实工具由 mcp 元
// 工具按需连接后查询）。
func TestMCPServersPromptInjectsInstructionsOnly(t *testing.T) {
	servers := []mcp.ServerInfo{
		{
			ID:           "github",
			Instructions: "Always search issues before creating them.",
			Tools: []mcp.CatalogTool{{
				Name:        "create_issue",
				Description: "Create an issue",
				InputSchema: json.RawMessage(`{"type":"object","properties":{"title":{"type":"string"}}}`),
			}},
		},
		{ID: "empty-hint", Tools: []mcp.CatalogTool{{Name: "ping"}}},
	}
	prompt := mcpServersPrompt(servers)

	if !strings.Contains(prompt, "## MCP 服务器") {
		t.Fatalf("missing MCP section:\n%s", prompt)
	}
	if !strings.Contains(prompt, "github") || !strings.Contains(prompt, "1 个工具") {
		t.Fatalf("server list with cached tool count expected:\n%s", prompt)
	}
	if !strings.Contains(prompt, "Always search issues before creating them.") {
		t.Fatalf("instructions not injected:\n%s", prompt)
	}
	// Tool schemas / names must NOT be part of the prompt.
	if strings.Contains(prompt, "create_issue") || strings.Contains(prompt, "properties") {
		t.Fatalf("tool details must not be injected into the system prompt:\n%s", prompt)
	}
	// The gateway usage hint must be present so the model knows how to use MCP.
	if !strings.Contains(prompt, "action=list_tools") {
		t.Fatalf("gateway usage hint missing:\n%s", prompt)
	}
}

// TestMCPServersPromptTruncatesInstructions caps oversized instructions so a
// verbose server cannot blow up the system prompt.
func TestMCPServersPromptTruncatesInstructions(t *testing.T) {
	long := strings.Repeat("x", mcpInstructionsPerServerChars+500)
	prompt := mcpServersPrompt([]mcp.ServerInfo{{ID: "verbose", Instructions: long}})
	if len(prompt) > mcpInstructionsPerServerChars+1000 {
		t.Fatalf("prompt not truncated: %d chars", len(prompt))
	}
	if !strings.Contains(prompt, "…") {
		t.Fatal("truncation marker missing")
	}
}

// TestBuildSystemPromptNoMCPToolsWhenUnconfigured: without servers the MCP
// section must not appear at all.
func TestBuildSystemPromptNoMCPToolsWhenUnconfigured(t *testing.T) {
	agent := Agent{ID: "build", Name: "Build", System: "sys body", Tools: []string{"write", "mcp"}}
	prompt := buildSystemPrompt(agent, "/w", "/w", false, "", true, nil, nil, 0, 0)
	if strings.Contains(prompt, "## MCP 服务器") {
		t.Fatal("MCP section must be absent when no server is configured")
	}
}
