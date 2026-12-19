package mcp

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"os"
	"path/filepath"
	"sort"
	"time"

	"github.com/prasenjeet-symon/minicode/internal/paths"
)

// Catalog persists what the last successful connection learned from each MCP
// server: the initialize instructions and the tool list/description.
//
// The whole point of the catalog is that the agent no longer needs a live
// connection to know what a server offers — the system prompt is built from
// this file and the process only dials a server when the model actually
// invokes it (see LazyProvider). One catalog file per installation (MCP
// config is global), so a restart does not lose the knowledge either.
type Catalog struct {
	Servers map[string]*CatalogServer `json:"servers"`
}

// CatalogServer is the cached description of one MCP server.
type CatalogServer struct {
	Instructions string        `json:"instructions,omitempty"`
	Tools        []CatalogTool `json:"tools"`
	UpdatedAt    time.Time     `json:"updatedAt"`
	// LastError keeps the reason of the most recent failed connection so the
	// settings page can explain why a cached entry is no longer live.
	LastError string `json:"lastError,omitempty"`
}

// CatalogTool is one tool of the cached tool list.
type CatalogTool struct {
	Name        string          `json:"name"`
	Description string          `json:"description,omitempty"`
	InputSchema json.RawMessage `json:"inputSchema,omitempty"`
}

// ToolCount returns the cached tool count of the server.
func (s *CatalogServer) ToolCount() int {
	if s == nil {
		return 0
	}
	return len(s.Tools)
}

// ToolNames returns the sorted cached tool names.
func (s *CatalogServer) ToolNames() []string {
	if s == nil {
		return nil
	}
	names := make([]string, 0, len(s.Tools))
	for _, t := range s.Tools {
		names = append(names, t.Name)
	}
	sort.Strings(names)
	return names
}

// CatalogPath returns the persisted catalog file location (global, like mcp.json).
func CatalogPath() string {
	return filepath.Join(paths.GlobalRoot(), "mcp-catalog.json")
}

// LoadCatalog reads the catalog file. A missing or unreadable file yields an
// empty (non-nil) catalog: the catalog is a cache, never a hard dependency.
func LoadCatalog(path string) *Catalog {
	cat := &Catalog{Servers: map[string]*CatalogServer{}}
	if path == "" {
		path = CatalogPath()
	}
	data, err := os.ReadFile(path)
	if err != nil {
		if !os.IsNotExist(err) {
			slog.Warn("mcp catalog read failed", "path", path, "err", err)
		}
		return cat
	}
	if err := json.Unmarshal(data, cat); err != nil {
		slog.Warn("mcp catalog unreadable, starting empty", "path", path, "err", err)
		return &Catalog{Servers: map[string]*CatalogServer{}}
	}
	if cat.Servers == nil {
		cat.Servers = map[string]*CatalogServer{}
	}
	return cat
}

// SaveCatalog writes the catalog atomically (temp file + rename).
func SaveCatalog(path string, cat *Catalog) error {
	if cat == nil {
		return nil
	}
	if path == "" {
		path = CatalogPath()
	}
	if cat.Servers == nil {
		cat.Servers = map[string]*CatalogServer{}
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(cat, "", "  ")
	if err != nil {
		return err
	}
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// buildCatalogServer snapshots a connection result into a cache entry. Tools
// are sorted by name so two snapshots of the same server compare equal.
func buildCatalogServer(instructions string, tools map[string]ToolDef) *CatalogServer {
	list := make([]CatalogTool, 0, len(tools))
	names := make([]string, 0, len(tools))
	for name := range tools {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		td := tools[name]
		list = append(list, CatalogTool{
			Name:        name,
			Description: td.Description,
			InputSchema: append(json.RawMessage(nil), td.InputSchema...),
		})
	}
	return &CatalogServer{
		Instructions: instructions,
		Tools:        list,
		UpdatedAt:    time.Now(),
	}
}

// CatalogServerEqual reports whether two snapshots describe the same server
// contents (instructions + tool name/description/schema).
func CatalogServerEqual(a, b *CatalogServer) bool {
	if a == nil || b == nil {
		return a == b
	}
	if a.Instructions != b.Instructions || len(a.Tools) != len(b.Tools) {
		return false
	}
	for i := range a.Tools {
		at, bt := a.Tools[i], b.Tools[i]
		if at.Name != bt.Name || at.Description != bt.Description || !bytes.Equal(at.InputSchema, bt.InputSchema) {
			return false
		}
	}
	return true
}

// Set records a successful connection result for one server.
func (c *Catalog) Set(serverID, instructions string, tools map[string]ToolDef) {
	if c.Servers == nil {
		c.Servers = map[string]*CatalogServer{}
	}
	c.Servers[serverID] = buildCatalogServer(instructions, tools)
}

// SetIfChanged records a successful connection result only when it differs
// from the cached entry (or clears a previous connection error). It reports
// whether anything changed so callers can skip the disk write when the cache
// is already up to date — the cache stays fixed unless the server changed.
func (c *Catalog) SetIfChanged(serverID, instructions string, tools map[string]ToolDef) bool {
	if c.Servers == nil {
		c.Servers = map[string]*CatalogServer{}
	}
	next := buildCatalogServer(instructions, tools)
	cached := c.Servers[serverID]
	if cached != nil && cached.LastError == "" && CatalogServerEqual(cached, next) {
		return false
	}
	c.Servers[serverID] = next
	return true
}

// SetError records that the last connection attempt failed, keeping the cached
// instructions/tool list intact so the prompt still knows the server exists.
func (c *Catalog) SetError(serverID, errMsg string) {
	if c.Servers == nil {
		c.Servers = map[string]*CatalogServer{}
	}
	srv := c.Servers[serverID]
	if srv == nil {
		srv = &CatalogServer{}
		c.Servers[serverID] = srv
	}
	srv.LastError = errMsg
}

// Prune drops cache entries whose server is no longer configured.
func (c *Catalog) Prune(keep map[string]bool) bool {
	if c == nil || c.Servers == nil {
		return false
	}
	changed := false
	for id := range c.Servers {
		if !keep[id] {
			delete(c.Servers, id)
			changed = true
		}
	}
	return changed
}

// Server returns the cached entry of a server (nil when unknown).
func (c *Catalog) Server(serverID string) *CatalogServer {
	if c == nil || c.Servers == nil {
		return nil
	}
	return c.Servers[serverID]
}

// TotalToolCount sums cached tool counts across servers.
func (c *Catalog) TotalToolCount() int {
	if c == nil {
		return 0
	}
	total := 0
	for _, s := range c.Servers {
		total += s.ToolCount()
	}
	return total
}

// Clone returns a shallow copy safe to read outside the provider lock.
func (c *Catalog) Clone() *Catalog {
	out := &Catalog{Servers: map[string]*CatalogServer{}}
	if c == nil {
		return out
	}
	for id, s := range c.Servers {
		if s == nil {
			continue
		}
		cp := *s
		cp.Tools = append([]CatalogTool(nil), s.Tools...)
		out.Servers[id] = &cp
	}
	return out
}
