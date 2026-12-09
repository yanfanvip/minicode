package tool

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/prasenjeet-symon/minicode/internal/session"
)

// ToolDef is the interface every tool must implement.
type ToolDef interface {
	ID() string
	Description() string
	Parameters() json.RawMessage
	Execute(ctx context.Context, args json.RawMessage, tctx Context) (Result, error)
}

// Context is passed to every tool execution.
type Context struct {
	SessionID  session.SessionID
	MessageID  session.MessageID
	Agent      string
	CallID     string
	Ctx        context.Context
	SessionDir string
	// ProjectDir is the repository workspace root (session ProjectID).
	ProjectDir string
	Ask        func(req PermissionRequest) error
	Metadata   func(meta MetadataUpdate) error
	// ModelSupportsImages is true when the session's active model accepts image
	// input. Tools may use this to return an image attachment alongside text.
	ModelSupportsImages bool
	// Model is the model ID the parent session is using.
	Model string
	// SyncCallGraph re-parses a source file into the call graph (optional).
	SyncCallGraph func(relPath string) error
	// SyncCallGraphBatch re-parses multiple files and should emit one update notification.
	SyncCallGraphBatch func(relPaths []string) error
	// SyncCallGraphChanged brings the whole index up to date with the source tree,
	// deciding for itself what is stale. It reports how many files it touched, and -1
	// when it declined because a full build was already running.
	//
	// This is for changes a tool cannot name — anything a shell command did, or an
	// edit made outside the session. write and edit know their own path and use
	// SyncCallGraph instead.
	SyncCallGraphChanged func() (int, error)
}

// PermissionRequest is sent when a tool needs user approval.
type PermissionRequest struct {
	ID        session.PermissionID
	SessionID session.SessionID
	Tool      string
	Input     string
}

// MetadataUpdate updates the running tool call's display metadata.
type MetadataUpdate struct {
	Title    string         `json:"title,omitempty"`
	Metadata map[string]any `json:"metadata,omitempty"`
}

// Result is returned from tool execution.
type Result struct {
	Title    string         `json:"title"`
	Metadata map[string]any `json:"metadata,omitempty"`
	Output   string         `json:"output"`
	// Image, when non-nil, is an image the tool wants the model to see. It is
	// delivered to the model alongside Output, in a provider-appropriate way.
	// Only honored for vision-capable models.
	Image *ResultImage `json:"image,omitempty"`
}

// ResultImage is an image attachment on a tool Result.
// Data is base64-encoded image bytes; MediaType is e.g. "image/jpeg".
type ResultImage struct {
	MediaType string `json:"mediaType"`
	Data      string `json:"data"`
}

// Registry holds all registered tools.
type Registry struct {
	tools map[string]ToolDef
}

func NewRegistry() *Registry {
	return &Registry{tools: make(map[string]ToolDef)}
}

func (r *Registry) Register(t ToolDef) {
	r.tools[t.ID()] = t
}

func (r *Registry) Get(id string) ToolDef {
	return r.tools[id]
}

func (r *Registry) List() []ToolDef {
	var result []ToolDef
	for _, t := range r.tools {
		result = append(result, t)
	}
	return result
}

func (r *Registry) ForAgent(toolIDs []string) []ToolDef {
	return ForAgentFromRegistries(toolIDs, r, nil)
}

// CanonicalName normalizes tool names from model output (casing/spacing drift).
func CanonicalName(name string) string {
	n := strings.TrimSpace(strings.ToLower(name))
	return strings.ReplaceAll(n, " ", "")
}

// ForAgentFromRegistries returns tool defs for agentToolIDs, checking primary
// then fallback (e.g. workspace registry then global browser_search).
func ForAgentFromRegistries(toolIDs []string, primary, fallback *Registry) []ToolDef {
	var result []ToolDef
	// Dedup by the RESOLVED tool's own ID(), not the raw requested string:
	// ResolveFromRegistries normalizes via CanonicalName before looking up,
	// so e.g. "read" and "Read" resolve to the identical ToolDef but would
	// not be caught as duplicates if `seen` were keyed by the raw id — the
	// same tool would be sent to the LLM provider twice.
	seen := make(map[string]bool)
	for _, id := range toolIDs {
		t := ResolveFromRegistries(id, primary, fallback)
		if t == nil || seen[t.ID()] {
			continue
		}
		result = append(result, t)
		seen[t.ID()] = true
	}
	return result
}

// ExcludeFromTools 返回去掉指定工具（按 CanonicalName 比较）后的副本。
// 用于按项目状态动态关闭某个工具（如 callgraph 索引未手动构建时不启用），
// 不改动注册表本身，注册表里的工具仍可被直接解析执行。
func ExcludeFromTools(tools []ToolDef, ids ...string) []ToolDef {
	if len(ids) == 0 {
		return tools
	}
	drop := make(map[string]bool, len(ids))
	for _, id := range ids {
		drop[CanonicalName(id)] = true
	}
	out := make([]ToolDef, 0, len(tools))
	for _, t := range tools {
		if t == nil {
			continue
		}
		if drop[CanonicalName(t.ID())] {
			continue
		}
		out = append(out, t)
	}
	return out
}

// ResolveFromRegistries finds a built-in tool by name across registries.
func ResolveFromRegistries(name string, primary, fallback *Registry) ToolDef {
	for _, id := range []string{CanonicalName(name), strings.TrimSpace(name)} {
		if id == "" {
			continue
		}
		if primary != nil {
			if t := primary.Get(id); t != nil {
				return t
			}
		}
		if fallback != nil && fallback != primary {
			if t := fallback.Get(id); t != nil {
				return t
			}
		}
	}
	return nil
}

// ToProviderTools converts tool definitions to provider format.
func ToProviderTools(tools []ToolDef) []map[string]any {
	result := make([]map[string]any, 0, len(tools))
	for _, t := range tools {
		result = append(result, map[string]any{
			"name":        t.ID(),
			"description": t.Description(),
			"parameters":  t.Parameters(),
		})
	}
	return result
}
