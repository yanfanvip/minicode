package tool

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/prasenjeet-symon/minicode/internal/mcp"
)

// MCPTool is the single built-in gateway tool for MCP servers. Real MCP tools
// are NOT injected into the model's tool list: the gateway connects to a
// server on demand, reports its tool list, and calls one tool at a time, so a
// session without MCP use never keeps an MCP process alive.
type MCPTool struct {
	// Provider resolves the lazy MCP provider (may be nil when MCP is unconfigured).
	Provider func() mcp.MetaProvider
}

// NewMCPTool builds the gateway tool for the given provider resolver.
func NewMCPTool(provider func() mcp.MetaProvider) MCPTool {
	return MCPTool{Provider: provider}
}

func (MCPTool) ID() string { return "mcp" }

func (MCPTool) Description() string {
	return `MCP 网关工具：MCP 服务器的工具不直接注入工具列表，按需连接后再查看/调用。
action=list_servers（默认）列出已配置的 MCP 服务器、连接状态与工具数；
action=list_tools 连接指定服务器（serverID）并返回其工具列表与参数 schema；
action=call 调用某个工具（serverID + tool + args JSON）；
action=close 立即断开指定服务器（serverID）或全部（不填 serverID）。
服务器空闲 5 分钟会自动断开，无需每次手动 close。`
}

func (MCPTool) Parameters() json.RawMessage {
	return json.RawMessage(`{
  "type": "object",
  "properties": {
    "action": {
      "type": "string",
      "enum": ["list_servers", "list_tools", "call", "close"],
      "description": "list_servers=列出服务器；list_tools=连接并查看工具；call=调用工具；close=断开连接"
    },
    "serverID": {
      "type": "string",
      "description": "MCP 服务器 ID（list_tools/call/close 需要）"
    },
    "tool": {
      "type": "string",
      "description": "要调用的工具名（call 需要，取自 list_tools 返回的名称）"
    },
    "args": {
      "type": "object",
      "description": "工具参数对象（call 使用）"
    }
  },
  "required": ["action"]
}`)
}

// maxMCPToolSchemaChars caps the size of one list_tools response.
const maxMCPToolSchemaChars = 24000

func (t MCPTool) Execute(ctx context.Context, args json.RawMessage, tctx Context) (Result, error) {
	var in struct {
		Action   string          `json:"action"`
		ServerID string          `json:"serverID"`
		Tool     string          `json:"tool"`
		Args     json.RawMessage `json:"args"`
	}
	if len(args) > 0 {
		if err := json.Unmarshal(args, &in); err != nil {
			return Result{}, fmt.Errorf("mcp: 参数不是合法 JSON: %w", err)
		}
	}
	action := strings.ToLower(strings.TrimSpace(in.Action))
	if action == "" {
		action = "list_servers"
	}
	serverID := strings.TrimSpace(in.ServerID)

	var provider mcp.MetaProvider
	if t.Provider != nil {
		provider = t.Provider()
	}
	if provider == nil {
		return Result{Title: "MCP", Output: "未配置 MCP 服务器（或 MCP 未启用）。"}, nil
	}

	switch action {
	case "list_servers":
		return Result{Title: "MCP 服务器", Output: formatMCPOverview(provider.Servers())}, nil

	case "list_tools":
		if serverID == "" {
			return Result{}, fmt.Errorf("mcp list_tools 需要 serverID")
		}
		tools, err := provider.ListTools(ctx, serverID)
		if err != nil {
			return Result{Title: "MCP " + serverID, Output: fmt.Sprintf("连接 %s 失败：%v", serverID, err)}, err
		}
		return Result{
			Title:    "MCP " + serverID,
			Output:   formatMCPToolList(provider.Servers(), serverID, tools),
			Metadata: map[string]any{"server": serverID, "tool_count": len(tools)},
		}, nil

	case "call":
		if serverID == "" || strings.TrimSpace(in.Tool) == "" {
			return Result{}, fmt.Errorf("mcp call 需要 serverID 与 tool")
		}
		var callArgs map[string]any
		if len(in.Args) > 0 && string(in.Args) != "null" {
			if err := json.Unmarshal(in.Args, &callArgs); err != nil {
				return Result{}, fmt.Errorf("mcp call: args 不是合法 JSON 对象: %w", err)
			}
		}
		output, duration, err := provider.CallTool(ctx, serverID, strings.TrimSpace(in.Tool), callArgs)
		title := "MCP " + serverID + "/" + strings.TrimSpace(in.Tool)
		metadata := map[string]any{"server": serverID, "tool": in.Tool, "duration_ms": duration.Milliseconds()}
		if err != nil {
			return Result{Title: title, Output: output, Metadata: metadata}, err
		}
		if output == "" {
			output = "（工具返回为空）"
		}
		return Result{Title: title, Output: output, Metadata: metadata}, nil

	case "close":
		if serverID == "" {
			provider.CloseAll()
			return Result{Title: "MCP", Output: "已断开全部 MCP 服务器连接。"}, nil
		}
		if err := provider.CloseServer(serverID); err != nil {
			return Result{Title: "MCP " + serverID, Output: err.Error()}, err
		}
		return Result{Title: "MCP " + serverID, Output: fmt.Sprintf("已断开 %s。", serverID)}, nil

	default:
		return Result{}, fmt.Errorf("mcp: 未知 action %q（可用 list_servers/list_tools/call/close）", in.Action)
	}
}

// formatMCPOverview renders the server list (state + cached tool count).
func formatMCPOverview(servers []mcp.ServerInfo) string {
	if len(servers) == 0 {
		return "未配置 MCP 服务器。"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "共 %d 台 MCP 服务器（工具列表见 action=list_tools）：\n", len(servers))
	for _, s := range servers {
		state := "未连接"
		if s.Connected {
			state = "已连接"
		}
		fmt.Fprintf(&b, "- %s：%d 个工具（%s）", s.ID, s.ToolCount(), state)
		if names := s.ToolNames(); len(names) > 0 {
			fmt.Fprintf(&b, "：%s", strings.Join(names, ", "))
		}
		b.WriteString("\n")
		if s.LastError != "" {
			fmt.Fprintf(&b, "  最近连接错误：%s\n", s.LastError)
		}
	}
	return b.String()
}

// formatMCPToolList renders one server's live tool list with parameter schemas.
func formatMCPToolList(servers []mcp.ServerInfo, serverID string, tools []mcp.CatalogTool) string {
	var b strings.Builder
	connected := "-"
	for _, s := range servers {
		if s.ID == serverID {
			connected = "未连接"
			if s.Connected {
				connected = "已连接"
			}
			break
		}
	}
	fmt.Fprintf(&b, "服务器 %s（%s）共 %d 个工具：\n", serverID, connected, len(tools))
	sorted := append([]mcp.CatalogTool(nil), tools...)
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].Name < sorted[j].Name })
	for _, td := range sorted {
		desc := strings.TrimSpace(td.Description)
		desc = strings.Join(strings.Fields(desc), " ")
		line := "- " + td.Name
		if desc != "" {
			line += "：" + truncateRunes(desc, 200)
		}
		b.WriteString(line)
		b.WriteString("\n")
		if len(td.InputSchema) > 0 && string(td.InputSchema) != "null" {
			b.WriteString("    参数：")
			b.WriteString(strings.TrimSpace(string(td.InputSchema)))
			b.WriteString("\n")
		}
		if b.Len() > maxMCPToolSchemaChars {
			b.WriteString("（工具列表过长，已截断）\n")
			break
		}
	}
	b.WriteString(fmt.Sprintf("\n调用方式：mcp(action=call, serverID=%q, tool=<工具名>, args={...})", serverID))
	return b.String()
}
