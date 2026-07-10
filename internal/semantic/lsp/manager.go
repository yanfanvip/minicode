package lsp

import (
	"os/exec"
	"sync"
	"time"
)

// Spec describes how to launch a language server.
type Spec struct {
	ID      string
	Command string
	Args    []string
}

// Manager lazily starts language servers per workspace.
type Manager struct {
	mu    sync.Mutex
	root  string
	specs map[string]Spec
}

func NewManager(root string) *Manager {
	return &Manager{
		root:  root,
		specs: defaultSpecs(),
	}
}

func defaultSpecs() map[string]Spec {
	return map[string]Spec{
		"go":         {ID: "go", Command: "gopls", Args: []string{"serve"}},
		"typescript": {ID: "typescript", Command: "typescript-language-server", Args: []string{"--stdio"}},
		"javascript": {ID: "javascript", Command: "typescript-language-server", Args: []string{"--stdio"}},
		"python":     {ID: "python", Command: "pyright-langserver", Args: []string{"--stdio"}},
		"rust":       {ID: "rust", Command: "rust-analyzer", Args: nil},
	}
}

// Available reports whether a language server binary exists on PATH.
func (m *Manager) Available(lang string) bool {
	spec, ok := m.specs[lang]
	if !ok {
		return false
	}
	_, err := exec.LookPath(spec.Command)
	return err == nil
}

// SpecFor returns the LSP spec for a language id.
func (m *Manager) SpecFor(lang string) (Spec, bool) {
	spec, ok := m.specs[lang]
	return spec, ok
}

// Shutdown releases resources (placeholder for future JSON-RPC clients).
func (m *Manager) Shutdown() {
	m.mu.Lock()
	defer m.mu.Unlock()
}

// IdleTimeout before recycling servers.
const IdleTimeout = 5 * time.Minute
