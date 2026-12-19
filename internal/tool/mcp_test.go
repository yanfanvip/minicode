package tool

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/prasenjeet-symon/minicode/internal/mcp"
)

// fakeMCP is an in-memory MetaProvider: no connections, no processes.
type fakeMCP struct {
	servers     []mcp.ServerInfo
	calls       []string
	closedIDs   []string
	closedAll   int
	failConnect bool
}

func (f *fakeMCP) Servers() []mcp.ServerInfo { return f.servers }

func (f *fakeMCP) EnsureConnected(_ context.Context, id string) error {
	if f.failConnect {
		return context.DeadlineExceeded
	}
	for i := range f.servers {
		if f.servers[i].ID == id {
			f.servers[i].Connected = true
			return nil
		}
	}
	return jsonErrUnknown(id)
}

func (f *fakeMCP) ListTools(ctx context.Context, id string) ([]mcp.CatalogTool, error) {
	if err := f.EnsureConnected(ctx, id); err != nil {
		return nil, err
	}
	for i := range f.servers {
		if f.servers[i].ID == id {
			return f.servers[i].Tools, nil
		}
	}
	return nil, jsonErrUnknown(id)
}

func (f *fakeMCP) CallTool(_ context.Context, serverID, toolName string, args map[string]any) (string, time.Duration, error) {
	f.calls = append(f.calls, serverID+"/"+toolName)
	return "called " + serverID + "/" + toolName + " with " + jsonString(args), time.Millisecond, nil
}

func (f *fakeMCP) CloseServer(id string) error {
	f.closedIDs = append(f.closedIDs, id)
	return nil
}

func (f *fakeMCP) Catalog() *mcp.Catalog {
	return &mcp.Catalog{Servers: map[string]*mcp.CatalogServer{}}
}

func (f *fakeMCP) CloseAll() { f.closedAll++ }

type unknownErr string

func (u unknownErr) Error() string { return "unknown server: " + string(u) }

func jsonErrUnknown(id string) error { return unknownErr(id) }

func jsonString(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func runMCPTool(t *testing.T, p mcp.MetaProvider, args string) (Result, error) {
	t.Helper()
	tt := NewMCPTool(func() mcp.MetaProvider { return p })
	return tt.Execute(context.Background(), json.RawMessage(args), Context{})
}

// TestMCPToolListServersMentionsCachedState: list_servers must report ids,
// counts and instructions-derived state without connecting.
func TestMCPToolListServers(t *testing.T) {
	p := &fakeMCP{servers: []mcp.ServerInfo{{
		ID:    "github",
		Tools: []mcp.CatalogTool{{Name: "search"}, {Name: "create"}},
	}}}
	res, err := runMCPTool(t, p, `{"action":"list_servers"}`)
	if err != nil {
		t.Fatalf("list_servers: %v", err)
	}
	for _, want := range []string{"github", "2 个工具", "未连接", "create, search"} {
		if !strings.Contains(res.Output, want) {
			t.Errorf("output missing %q:\n%s", want, res.Output)
		}
	}
}

// TestMCPToolListToolsConnectsAndReturnsSchemas verifies a use connects and
// reports the tool list with parameter schemas.
func TestMCPToolListTools(t *testing.T) {
	schema := json.RawMessage(`{"type":"object","properties":{"q":{"type":"string"}}}`)
	p := &fakeMCP{servers: []mcp.ServerInfo{{
		ID: "github",
		Tools: []mcp.CatalogTool{
			{Name: "search", Description: "Search issues", InputSchema: schema},
		},
	}}}
	res, err := runMCPTool(t, p, `{"action":"list_tools","serverID":"github"}`)
	if err != nil {
		t.Fatalf("list_tools: %v", err)
	}
	for _, want := range []string{"github", "search", "Search issues", `"properties"`} {
		if !strings.Contains(res.Output, want) {
			t.Errorf("output missing %q:\n%s", want, res.Output)
		}
	}
	if !p.servers[0].Connected {
		t.Fatal("list_tools should have connected the server")
	}
}

// TestMCPToolCallRoutesToServer checks action=call dispatches to the right
// server with parsed arguments.
func TestMCPToolCall(t *testing.T) {
	p := &fakeMCP{servers: []mcp.ServerInfo{{ID: "github"}}}
	res, err := runMCPTool(t, p, `{"action":"call","serverID":"github","tool":"search","args":{"q":"mcp"}}`)
	if err != nil {
		t.Fatalf("call: %v", err)
	}
	if len(p.calls) != 1 || p.calls[0] != "github/search" {
		t.Fatalf("calls = %v", p.calls)
	}
	if !strings.Contains(res.Output, `"q":"mcp"`) {
		t.Fatalf("args not forwarded: %s", res.Output)
	}
}

// TestMCPToolClose: action=close disconnects one server or all of them.
func TestMCPToolClose(t *testing.T) {
	p := &fakeMCP{servers: []mcp.ServerInfo{{ID: "github"}}}
	if _, err := runMCPTool(t, p, `{"action":"close","serverID":"github"}`); err != nil {
		t.Fatalf("close: %v", err)
	}
	if len(p.closedIDs) != 1 || p.closedIDs[0] != "github" {
		t.Fatalf("closedIDs = %v", p.closedIDs)
	}
	if _, err := runMCPTool(t, p, `{"action":"close"}`); err != nil {
		t.Fatalf("close all: %v", err)
	}
	if p.closedAll != 1 {
		t.Fatalf("CloseAll called %d times", p.closedAll)
	}
}

// TestMCPToolMissingServerField: list_tools without serverID is a usage error.
func TestMCPToolMissingServerField(t *testing.T) {
	p := &fakeMCP{}
	if _, err := runMCPTool(t, p, `{"action":"list_tools"}`); err == nil {
		t.Fatal("expected an error when serverID is missing")
	}
	if _, err := runMCPTool(t, p, `{"action":"call","serverID":"x"}`); err == nil {
		t.Fatal("expected an error when tool is missing")
	}
}

// TestMCPToolNilProvider refuses gracefully when MCP is not configured.
func TestMCPToolNilProvider(t *testing.T) {
	res, err := runMCPTool(t, nil, `{"action":"list_servers"}`)
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if !strings.Contains(res.Output, "未配置") {
		t.Fatalf("output = %q", res.Output)
	}
}

// TestMCPToolSubServiceAliasListTools: a gateway sub-service name works as
// serverID — list_tools resolves it to the hosting server and filters its tools.
func TestMCPToolSubServiceAliasListTools(t *testing.T) {
	p := &fakeMCP{servers: []mcp.ServerInfo{{
		ID: "mcp-server",
		Tools: []mcp.CatalogTool{
			{Name: "supubao_hash", Description: "hash"},
			{Name: "supubao_time", Description: "time"},
			{Name: "obscura_open", Description: "open"},
		},
	}}}
	res, err := runMCPTool(t, p, `{"action":"list_tools","serverID":"supubao"}`)
	if err != nil {
		t.Fatalf("list_tools alias: %v", err)
	}
	for _, want := range []string{"supubao_hash", "supubao_time", "mcp-server"} {
		if !strings.Contains(res.Output, want) {
			t.Errorf("output missing %q:\n%s", want, res.Output)
		}
	}
	if strings.Contains(res.Output, "obscura_open") {
		t.Errorf("filtered tool leaked into output:\n%s", res.Output)
	}
	if !p.servers[0].Connected {
		t.Fatal("alias list_tools should have connected the hosting server")
	}
}

// TestMCPToolSubServiceAliasCall: call accepts a sub-service name with either
// the bare tool name or the prefixed one, routing to the hosting server.
func TestMCPToolSubServiceAliasCall(t *testing.T) {
	p := &fakeMCP{servers: []mcp.ServerInfo{{
		ID: "mcp-server",
		Tools: []mcp.CatalogTool{
			{Name: "supubao_hash"}, {Name: "supubao_time"}, {Name: "obscura_open"},
		},
	}}}
	if _, err := runMCPTool(t, p, `{"action":"call","serverID":"supubao","tool":"hash","args":{"text":"x"}}`); err != nil {
		t.Fatalf("alias call bare: %v", err)
	}
	if _, err := runMCPTool(t, p, `{"action":"call","serverID":"supubao","tool":"supubao_hash"}`); err != nil {
		t.Fatalf("alias call prefixed: %v", err)
	}
	want := []string{"mcp-server/supubao_hash", "mcp-server/supubao_hash"}
	if len(p.calls) != 2 || p.calls[0] != want[0] || p.calls[1] != want[1] {
		t.Fatalf("calls = %v, want %v", p.calls, want)
	}
}

// TestMCPToolUnknownServerMentionsAliases: unknown serverID errors list the
// configured ids and known gateway sub-service aliases.
func TestMCPToolUnknownServerMentionsAliases(t *testing.T) {
	p := &fakeMCP{servers: []mcp.ServerInfo{{
		ID: "mcp-server",
		Tools: []mcp.CatalogTool{
			{Name: "supubao_hash"}, {Name: "supubao_time"}, {Name: "obscura_open"},
		},
	}}}
	_, err := runMCPTool(t, p, `{"action":"list_tools","serverID":"nope"}`)
	if err == nil {
		t.Fatal("expected an error for an unknown server")
	}
	for _, want := range []string{"mcp-server", "supubao"} {
		if !strings.Contains(err.Error(), want) {
			t.Errorf("error missing %q: %v", want, err)
		}
	}
}

// TestMCPToolAmbiguousAliasNotResolved: an alias matching two servers equally
// stays unresolved instead of guessing.
func TestMCPToolAmbiguousAliasNotResolved(t *testing.T) {
	p := &fakeMCP{servers: []mcp.ServerInfo{
		{ID: "a", Tools: []mcp.CatalogTool{{Name: "data_one"}, {Name: "data_two"}}},
		{ID: "b", Tools: []mcp.CatalogTool{{Name: "data_three"}, {Name: "data_four"}}},
	}}
	if _, err := runMCPTool(t, p, `{"action":"list_tools","serverID":"data"}`); err == nil {
		t.Fatal("ambiguous alias should not resolve")
	}
}

// TestMCPToolOverviewListsSubServices: list_servers advertises sub-service
// aliases grouped from cached tool prefixes.
func TestMCPToolOverviewListsSubServices(t *testing.T) {
	p := &fakeMCP{servers: []mcp.ServerInfo{{
		ID: "mcp-server",
		Tools: []mcp.CatalogTool{
			{Name: "supubao_hash"}, {Name: "supubao_time"}, {Name: "obscura_open"},
		},
	}}}
	res, err := runMCPTool(t, p, `{"action":"list_servers"}`)
	if err != nil {
		t.Fatalf("list_servers: %v", err)
	}
	if !strings.Contains(res.Output, "子服务") || !strings.Contains(res.Output, "supubao") {
		t.Errorf("overview missing sub-service hint:\n%s", res.Output)
	}
}
