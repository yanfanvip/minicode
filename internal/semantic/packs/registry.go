package packs

import (
	"strings"

	"github.com/odvcencio/gotreesitter/grammars"
)

// Pack describes a supported language for indexing and optional LSP.
type Pack struct {
	ID         string
	Extensions []string
	LSPCommand string
}

var registry []Pack

func init() {
	registry = []Pack{
		{ID: "go", Extensions: []string{".go"}, LSPCommand: "gopls"},
		{ID: "python", Extensions: []string{".py", ".pyw"}, LSPCommand: "pyright-langserver"},
		{ID: "javascript", Extensions: []string{".js", ".jsx", ".mjs", ".cjs"}, LSPCommand: "typescript-language-server"},
		{ID: "typescript", Extensions: []string{".ts"}, LSPCommand: "typescript-language-server"},
		{ID: "tsx", Extensions: []string{".tsx"}, LSPCommand: "typescript-language-server"},
		{ID: "rust", Extensions: []string{".rs"}, LSPCommand: "rust-analyzer"},
		{ID: "java", Extensions: []string{".java"}, LSPCommand: "jdtls"},
		{ID: "csharp", Extensions: []string{".cs"}, LSPCommand: "csharp-ls"},
		{ID: "kotlin", Extensions: []string{".kt", ".kts"}, LSPCommand: "kotlin-language-server"},
		{ID: "cpp", Extensions: []string{".cpp", ".cc", ".cxx", ".h", ".hpp", ".hh"}, LSPCommand: "clangd"},
		{ID: "ruby", Extensions: []string{".rb"}, LSPCommand: "solargraph"},
		{ID: "php", Extensions: []string{".php"}, LSPCommand: "intelephense"},
		{ID: "swift", Extensions: []string{".swift"}, LSPCommand: "sourcekit-lsp"},
		{ID: "scala", Extensions: []string{".scala"}, LSPCommand: "metals"},
		{ID: "vue", Extensions: []string{".vue"}, LSPCommand: "vue-language-server"},
	}
}

// All returns registered language packs.
func All() []Pack {
	out := make([]Pack, len(registry))
	copy(out, registry)
	return out
}

// DetectPack finds a pack by file path using gotreesitter detection.
func DetectPack(path string) *Pack {
	entry := grammars.DetectLanguage(path)
	if entry == nil {
		return nil
	}
	for i := range registry {
		if registry[i].ID == entry.Name {
			return &registry[i]
		}
	}
	// Extension fallback for packs tree-sitter may name differently
	ext := strings.ToLower(path[strings.LastIndex(path, "."):])
	for i := range registry {
		for _, e := range registry[i].Extensions {
			if e == ext {
				return &registry[i]
			}
		}
	}
	return nil
}

// SupportedExtensions lists all file extensions from packs.
func SupportedExtensions() []string {
	var out []string
	for _, p := range registry {
		out = append(out, p.Extensions...)
	}
	return out
}
