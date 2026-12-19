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
聚合网关的子服务名也可以当 serverID 用（如 supubao 会自动解析到工具名前缀 supubao_ 所属的服务器）。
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
      "description": "要调用的工具名（call 需要，取自 list_tools 返回的名称；serverID 为聚合网关子服务名时可用裸名，如 hash）"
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
		servers := provider.Servers()
		if srv, ok := findMCPServer(servers, serverID); ok {
			serverID = srv.ID
			tools, err := provider.ListTools(ctx, serverID)
			if err != nil {
				return Result{Title: "MCP " + serverID, Output: fmt.Sprintf("连接 %s 失败：%v", serverID, err)}, err
			}
			return Result{
				Title:    "MCP " + serverID,
				Output:   formatMCPToolList(provider.Servers(), serverID, tools),
				Metadata: map[string]any{"server": serverID, "tool_count": len(tools)},
			}, nil
		}
		// 未精确命中服务器 ID：尝试按聚合网关的子服务别名解析（如 supubao →
		// 工具名前缀 supubao_ 所属的服务器）。缓存里还没有工具列表时，先连一次刷新。
		alias, ok := resolveMCPSubService(servers, serverID)
		if !ok && mcpCachedToolTotal(servers) == 0 {
			servers = warmMCPCatalog(ctx, provider, servers, serverID)
			alias, ok = resolveMCPSubService(servers, serverID)
		}
		if !ok {
			err := unknownMCPServerErr(servers, serverID)
			return Result{Title: "MCP " + serverID, Output: err.Error()}, err
		}
		if err := provider.EnsureConnected(ctx, alias.ServerID); err != nil {
			return Result{Title: "MCP " + serverID, Output: fmt.Sprintf("连接 %s 失败：%v", alias.ServerID, err)}, err
		}
		servers = provider.Servers()
		tools := filterMCPToolsByAlias(mcpServerTools(servers, alias.ServerID), alias.Alias)
		if len(tools) == 0 {
			err := fmt.Errorf("mcp server %q has no tools prefixed %q（可用子服务：%s）",
				alias.ServerID, alias.Alias+"_", strings.Join(mcpSubServiceAliases(mcpServerInfo(servers, alias.ServerID)), ", "))
			return Result{Title: "MCP " + serverID, Output: err.Error()}, err
		}
		out := fmt.Sprintf("子服务 %s 解析为聚合服务器 %s（工具名前缀 %s_）；serverID 继续用 %q、tool 可写工具名或裸名（如 %s）均可。\n",
			alias.Alias, alias.ServerID, alias.Alias, alias.Alias, stripMCPAliasPrefix(tools[0].Name, alias.Alias))
		out += formatMCPToolList(provider.Servers(), alias.ServerID, tools)
		return Result{
			Title:    "MCP " + alias.Alias,
			Output:   out,
			Metadata: map[string]any{"server": alias.ServerID, "alias": alias.Alias, "tool_count": len(tools)},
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
		tool := strings.TrimSpace(in.Tool)
		displayServer := serverID
		servers := provider.Servers()
		if srv, ok := findMCPServer(servers, serverID); ok {
			serverID = srv.ID
		} else {
			alias, ok := resolveMCPSubService(servers, serverID)
			if !ok && mcpCachedToolTotal(servers) == 0 {
				servers = warmMCPCatalog(ctx, provider, servers, serverID)
				alias, ok = resolveMCPSubService(servers, serverID)
			}
			if !ok {
				err := unknownMCPServerErr(servers, serverID)
				return Result{Title: "MCP " + serverID, Output: err.Error()}, err
			}
			serverID = alias.ServerID
			if pfx, ok := mcpToolAliasPrefix(tool); !ok || !strings.EqualFold(pfx, alias.Alias) {
				tool = alias.Alias + "_" + tool
			}
		}
		output, duration, err := provider.CallTool(ctx, serverID, tool, callArgs)
		title := "MCP " + displayServer + "/" + tool
		metadata := map[string]any{"server": serverID, "tool": tool, "duration_ms": duration.Milliseconds()}
		if displayServer != serverID {
			metadata["alias"] = displayServer
		}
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
		target := serverID
		servers := provider.Servers()
		if srv, ok := findMCPServer(servers, serverID); ok {
			target = srv.ID
		} else if alias, ok := resolveMCPSubService(servers, serverID); ok {
			target = alias.ServerID
		}
		if err := provider.CloseServer(target); err != nil {
			return Result{Title: "MCP " + serverID, Output: err.Error()}, err
		}
		if target != serverID {
			return Result{Title: "MCP " + serverID, Output: fmt.Sprintf("已断开 %s（子服务 %s 所属的聚合服务器）。", target, serverID)}, nil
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
		if aliases := mcpSubServiceAliases(s); len(aliases) > 0 {
			fmt.Fprintf(&b, "  子服务（可直接当 serverID 用）：%s\n", strings.Join(aliases, ", "))
		}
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

// mcpSubService is one sub-service alias of an aggregation gateway (its tool
// names are prefixed "{alias}_", e.g. supubao_hash on the GoModel gateway).
type mcpSubService struct {
	Alias    string
	ServerID string
}

// findMCPServer resolves a configured server id (exact, then case-insensitive).
func findMCPServer(servers []mcp.ServerInfo, id string) (mcp.ServerInfo, bool) {
	for _, s := range servers {
		if s.ID == id {
			return s, true
		}
	}
	for _, s := range servers {
		if strings.EqualFold(s.ID, id) {
			return s, true
		}
	}
	return mcp.ServerInfo{}, false
}

// mcpServerInfo returns the configured server info by id.
func mcpServerInfo(servers []mcp.ServerInfo, id string) mcp.ServerInfo {
	s, _ := findMCPServer(servers, id)
	return s
}

// mcpServerTools returns the cached tool list of one server.
func mcpServerTools(servers []mcp.ServerInfo, id string) []mcp.CatalogTool {
	s, ok := findMCPServer(servers, id)
	if !ok {
		return nil
	}
	return s.Tools
}

// mcpCachedToolTotal counts cached tools across all servers (0 = catalog cold).
func mcpCachedToolTotal(servers []mcp.ServerInfo) int {
	total := 0
	for _, s := range servers {
		total += len(s.Tools)
	}
	return total
}

// mcpToolAliasPrefix splits a gateway-prefixed tool name into its sub-service
// alias: "supubao_hash" → "supubao", "savantcat-cn__qa" → "savantcat-cn".
// Names without a separator have no alias.
func mcpToolAliasPrefix(tool string) (string, bool) {
	for i := 0; i < len(tool); i++ {
		if tool[i] == '_' && i > 0 {
			return tool[:i], true
		}
	}
	return "", false
}

// countMCPAliasTools counts tools of the server prefixed with alias+"_".
func countMCPAliasTools(tools []mcp.CatalogTool, alias string) int {
	n := 0
	for _, t := range tools {
		if pfx, ok := mcpToolAliasPrefix(t.Name); ok && strings.EqualFold(pfx, alias) {
			n++
		}
	}
	return n
}

// resolveMCPSubService maps an unknown serverID to the server hosting the
// sub-service: the server with the most tools prefixed "{alias}_" wins, and a
// tie between servers is ambiguous (no alias). A server whose id equals the
// alias is not a match (exact id is handled separately).
func resolveMCPSubService(servers []mcp.ServerInfo, alias string) (mcpSubService, bool) {
	if alias == "" {
		return mcpSubService{}, false
	}
	best, bestCount, tie := "", 0, false
	for _, s := range servers {
		if strings.EqualFold(s.ID, alias) {
			continue
		}
		n := countMCPAliasTools(s.Tools, alias)
		if n == 0 {
			continue
		}
		switch {
		case n > bestCount:
			best, bestCount, tie = s.ID, n, false
		case n == bestCount:
			tie = true
		}
	}
	if best == "" || tie {
		return mcpSubService{}, false
	}
	return mcpSubService{Alias: alias, ServerID: best}, true
}

// warmMCPCatalog connects the servers that have no cached tools yet so the
// alias lookup can see their prefixes (only used when the catalog is cold).
func warmMCPCatalog(ctx context.Context, provider mcp.MetaProvider, servers []mcp.ServerInfo, _ string) []mcp.ServerInfo {
	for _, s := range servers {
		if len(s.Tools) > 0 {
			continue
		}
		_ = provider.EnsureConnected(ctx, s.ID)
	}
	return provider.Servers()
}

// filterMCPToolsByAlias keeps only the tools prefixed "{alias}_".
func filterMCPToolsByAlias(tools []mcp.CatalogTool, alias string) []mcp.CatalogTool {
	out := make([]mcp.CatalogTool, 0, len(tools))
	for _, t := range tools {
		if pfx, ok := mcpToolAliasPrefix(t.Name); ok && strings.EqualFold(pfx, alias) {
			out = append(out, t)
		}
	}
	return out
}

// stripMCPAliasPrefix trims the "{alias}_" prefix off a tool name for display.
func stripMCPAliasPrefix(tool, alias string) string {
	if len(tool) > len(alias)+1 && strings.EqualFold(tool[:len(alias)], alias) && tool[len(alias)] == '_' {
		return strings.TrimLeft(tool[len(alias):], "_")
	}
	return tool
}

// mcpSubServiceAliases lists the sub-service aliases of one server (prefixes
// with at least 2 tools, sorted) so the overview can advertise them.
func mcpSubServiceAliases(s mcp.ServerInfo) []string {
	counts := map[string]int{}
	for _, t := range s.Tools {
		pfx, ok := mcpToolAliasPrefix(t.Name)
		if !ok || strings.EqualFold(pfx, s.ID) {
			continue
		}
		counts[strings.ToLower(pfx)]++
	}
	out := make([]string, 0, len(counts))
	for alias, n := range counts {
		if n >= 2 {
			out = append(out, alias)
		}
	}
	sort.Strings(out)
	return out
}

// unknownMCPServerErr reports an unknown serverID with the configured ids and
// the known gateway sub-service aliases as candidates.
func unknownMCPServerErr(servers []mcp.ServerInfo, id string) error {
	ids := make([]string, 0, len(servers))
	aliases := make([]string, 0)
	for _, s := range servers {
		ids = append(ids, s.ID)
		aliases = append(aliases, mcpSubServiceAliases(s)...)
	}
	sort.Strings(ids)
	sort.Strings(aliases)
	msg := fmt.Sprintf("unknown MCP server: %s（可用 serverID：%s", id, strings.Join(ids, ", "))
	if len(aliases) > 0 {
		msg += "；或聚合子服务名：" + strings.Join(aliases, ", ")
	}
	msg += "）"
	return fmt.Errorf("%s", msg)
}
