package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"runtime"
	"strings"
	"time"

	mcpclient "github.com/mark3labs/mcp-go/client"
	mcptransport "github.com/mark3labs/mcp-go/client/transport"
	"github.com/mark3labs/mcp-go/mcp"
)

// ToolDef describes a tool discovered from an MCP server.
type ToolDef struct {
	Name        string
	Description string
	InputSchema json.RawMessage
}

// Client wraps an MCP client for communicating with MCP servers.
type Client struct {
	client *mcpclient.Client
	tools  map[string]ToolDef
	cfg    ServerConfig
	// instructions is the server-provided usage hint returned by initialize.
	// It is persisted in the catalog so the system prompt can carry it without
	// a live connection.
	instructions string
	// callSem serializes CallTool invocations against this Client (a single
	// stdio/JSON-RPC connection isn't safe for concurrent calls). It's a
	// 1-buffered channel rather than a sync.Mutex so acquiring it can respect
	// context cancellation — see CallTool.
	callSem chan struct{}
}

func newCallSem() chan struct{} {
	return make(chan struct{}, 1)
}

// NewClient connects to an MCP server (stdio or remote HTTP/SSE).
func NewClient(ctx context.Context, cfg ServerConfig) (*Client, error) {
	c := &Client{cfg: cfg, callSem: newCallSem()}
	if cfg.IsRemote() {
		return c.connectRemote(ctx)
	}
	return c.connectStdio(ctx)
}

func (c *Client) connectStdio(ctx context.Context) (*Client, error) {
	env := enrichSpawnEnv(os.Environ())
	env = append(env, c.cfg.Env...)

	client, err := mcpclient.NewStdioMCPClientWithOptions(
		c.cfg.Command,
		env,
		c.cfg.Args,
		mcptransport.WithCommandLogger(quietStdioLogger{}),
	)
	if err != nil {
		return nil, fmt.Errorf("spawn mcp server %q: %w", c.cfg.Command, err)
	}
	c.client = client

	if err := c.initialize(ctx); err != nil {
		if tail := readStderrTail(client); tail != "" {
			err = fmt.Errorf("%w; stderr: %s", err, tail)
		}
		client.Close()
		return nil, wrapInitializeError(c.cfg, err)
	}
	if err := c.discoverTools(ctx); err != nil {
		client.Close()
		return nil, err
	}
	return c, nil
}

func (c *Client) connectRemote(ctx context.Context) (*Client, error) {
	modes := remoteConnectModes(c.cfg.Transport)
	var lastErr error
	for _, mode := range modes {
		client, err := c.dialRemote(ctx, mode)
		if err == nil {
			return client, nil
		}
		lastErr = err
		slog.Debug("mcp remote connect failed", "url", c.cfg.URL, "mode", mode, "err", err)
	}
	if lastErr == nil {
		lastErr = fmt.Errorf("no remote transport modes to try")
	}
	return nil, fmt.Errorf("mcp remote connect %q: %w", c.cfg.URL, lastErr)
}

func remoteConnectModes(transport string) []string {
	switch transport {
	case TransportSSE:
		return []string{TransportSSE}
	case TransportHTTP:
		return []string{TransportHTTP}
	default:
		return []string{TransportHTTP, TransportSSE}
	}
}

func (c *Client) dialRemote(ctx context.Context, mode string) (*Client, error) {
	headers := c.cfg.Headers
	if headers == nil {
		headers = map[string]string{}
	}

	var (
		client *mcpclient.Client
		err    error
	)
	switch mode {
	case TransportSSE:
		client, err = mcpclient.NewSSEMCPClient(c.cfg.URL, mcpclient.WithHeaders(headers))
	case TransportHTTP:
		client, err = mcpclient.NewStreamableHttpClient(c.cfg.URL, mcptransport.WithHTTPHeaders(headers))
	default:
		return nil, fmt.Errorf("unsupported remote mode %q", mode)
	}
	if err != nil {
		return nil, err
	}

	startCtx, cancel := context.WithTimeout(ctx, remoteStartTimeout(c.cfg))
	defer cancel()
	if err := client.Start(startCtx); err != nil {
		_ = client.Close()
		return nil, fmt.Errorf("start %s transport: %w", mode, err)
	}

	out := &Client{client: client, cfg: c.cfg, callSem: newCallSem()}
	if err := out.initialize(ctx); err != nil {
		_ = client.Close()
		return nil, wrapInitializeError(c.cfg, err)
	}
	if err := out.discoverTools(ctx); err != nil {
		_ = client.Close()
		return nil, err
	}
	slog.Debug("mcp remote client connected", "url", c.cfg.URL, "mode", mode, "tools", len(out.tools))
	return out, nil
}

func (c *Client) initialize(ctx context.Context) error {
	initReq := mcp.InitializeRequest{
		Params: mcp.InitializeParams{
			ProtocolVersion: "2024-11-05",
			ClientInfo: mcp.Implementation{
				Name:    "minicode",
				Version: "0.1.0",
			},
		},
	}
	initCtx, cancel := context.WithTimeout(ctx, initTimeoutFor(c.cfg))
	defer cancel()

	result, err := c.client.Initialize(initCtx, initReq)
	if err != nil {
		return err
	}
	if result != nil {
		c.instructions = strings.TrimSpace(result.Instructions)
	}
	return nil
}

// Instructions returns the server-declared usage hint (may be empty).
func (c *Client) Instructions() string {
	if c == nil {
		return ""
	}
	return c.instructions
}

// Ping checks the connection is still alive. The MCP spec defines "ping" as a
// cheap liveness probe, which is what an idle keep-alive uses — it does not
// re-list tools, so a live client never needs a reconnect just to stay known.
func (c *Client) Ping(ctx context.Context) error {
	if c == nil || c.client == nil {
		return fmt.Errorf("mcp client not connected")
	}
	pingCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	return c.client.Ping(pingCtx)
}

func (c *Client) discoverTools(ctx context.Context) error {
	toolsCtx, cancel := context.WithTimeout(ctx, listToolsTimeoutFor(c.cfg))
	defer cancel()

	result, err := c.client.ListTools(toolsCtx, mcp.ListToolsRequest{})
	if err != nil {
		return fmt.Errorf("mcp list tools: %w", err)
	}

	c.tools = make(map[string]ToolDef, len(result.Tools))
	for _, t := range result.Tools {
		schema, _ := json.Marshal(t.InputSchema)
		c.tools[t.Name] = ToolDef{
			Name:        t.Name,
			Description: t.Description,
			InputSchema: schema,
		}
	}

	if !c.cfg.IsRemote() {
		slog.Debug("mcp client connected", "server", c.cfg.Command, "tools", len(c.tools))
		for name := range c.tools {
			slog.Debug("mcp tool discovered", "name", name)
		}
	}
	return nil
}

// Close shuts down the MCP client and its child process.
func (c *Client) Close() error {
	if c.client != nil {
		return c.client.Close()
	}
	return nil
}

// HasTool returns true if the server has a tool whose name contains the given substring.
func (c *Client) HasTool(name string) bool {
	for k := range c.tools {
		if strings.Contains(k, name) {
			return true
		}
	}
	return false
}

// Tools returns all discovered tool definitions.
func (c *Client) Tools() map[string]ToolDef {
	return c.tools
}

// CallTool invokes a tool on the MCP server.
func (c *Client) CallTool(ctx context.Context, name string, arguments map[string]any) (string, time.Duration, error) {
	// Acquire callSem in a way that respects ctx: a plain sync.Mutex.Lock()
	// can't be interrupted, so a call queued behind another call hung against
	// this same server would ignore its own cancellation and wait out the
	// other call's full 30s timeout regardless of what its caller wanted.
	select {
	case c.callSem <- struct{}{}:
	case <-ctx.Done():
		return "", 0, ctx.Err()
	}
	defer func() { <-c.callSem }()

	callCtx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()

	start := time.Now()
	result, err := c.client.CallTool(callCtx, mcp.CallToolRequest{
		Params: mcp.CallToolParams{
			Name:      name,
			Arguments: arguments,
		},
	})
	duration := time.Since(start)

	if err != nil {
		slog.Debug("mcp tool call", "tool", name, "duration_ms", duration.Milliseconds(), "err", err)
		return "", duration, fmt.Errorf("call tool %q: %w", name, err)
	}

	text, callErr := classifyToolResult(name, result)
	slog.Debug("mcp tool call", "tool", name, "duration_ms", duration.Milliseconds(), "isError", callErr != nil)
	return text, duration, callErr
}

// classifyToolResult converts a successful JSON-RPC CallToolResult into
// (text, error). The RPC itself succeeding does not mean the tool call
// succeeded: per the MCP spec, a tool reports an application-level failure
// via CallToolResult.IsError while the RPC still returns normally. Without
// checking it, such a failure would be persisted as session.ToolCompleted —
// the P2 consecutive-failure guard could never trip for a genuinely failing
// MCP tool, and the model/user may believe a failed operation succeeded.
func classifyToolResult(name string, result *mcp.CallToolResult) (string, error) {
	text := extractText(result)
	if result != nil && result.IsError {
		return text, fmt.Errorf("tool %q reported an error: %s", name, text)
	}
	return text, nil
}

func extractText(result *mcp.CallToolResult) string {
	if result == nil {
		return ""
	}

	for _, content := range result.Content {
		if tc, ok := content.(mcp.TextContent); ok && tc.Text != "" {
			return tc.Text
		}
	}

	b, _ := json.Marshal(result)
	return string(b)
}

func initTimeoutFor(cfg ServerConfig) time.Duration {
	if cfg.IsRemote() {
		return 30 * time.Second
	}
	if usesNPX(cfg) {
		return 90 * time.Second
	}
	return 20 * time.Second
}

func listToolsTimeoutFor(cfg ServerConfig) time.Duration {
	if cfg.IsRemote() {
		return 20 * time.Second
	}
	if usesNPX(cfg) {
		return 30 * time.Second
	}
	return 15 * time.Second
}

func remoteStartTimeout(cfg ServerConfig) time.Duration {
	_ = cfg
	return 30 * time.Second
}

func usesNPX(cfg ServerConfig) bool {
	if isNpxCommand(cfg.Command) {
		return true
	}
	for _, arg := range cfg.Args {
		a := strings.TrimSpace(arg)
		if strings.EqualFold(a, "npx") {
			return true
		}
	}
	line := strings.Join(append([]string{cfg.Command}, cfg.Args...), " ")
	return strings.Contains(line, "npx")
}

func wrapInitializeError(cfg ServerConfig, err error) error {
	msg := err.Error()
	if strings.Contains(msg, "transport closed") || strings.Contains(msg, "EOF") {
		hint := "MCP 子进程在握手完成前退出"
		if cfg.IsRemote() {
			hint = "无法与远程 MCP 服务器完成握手，请检查 URL、headers 及传输类型（SSE / Streamable HTTP）"
		} else if usesNPX(cfg) {
			hint += "；npx 首次下载包可能较慢（最多等待 90s），请稍后重试或先在终端手动运行一次相同命令"
			if runtime.GOOS != "windows" {
				hint += "；Linux 下若使用 nvm，请确保配置为 command=npx（勿用 Windows 的 cmd /c），或填写 npx 的完整路径"
			}
		}
		hint += "；请确认 MCP 服务器不向 stdout 输出非 JSON 日志（日志应写入 stderr）"
		return fmt.Errorf("mcp initialize: %w (%s)", err, hint)
	}
	return fmt.Errorf("mcp initialize: %w", err)
}

func readStderrTail(client *mcpclient.Client) string {
	r, ok := mcpclient.GetStderr(client)
	if !ok || r == nil {
		return ""
	}
	buf := make([]byte, 2048)
	n, _ := r.Read(buf)
	return strings.TrimSpace(string(buf[:n]))
}
