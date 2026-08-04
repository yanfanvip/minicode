package packs

import (
	"strings"

	"github.com/odvcencio/gotreesitter/grammars"
)

// Pack describes a supported language for indexing.
type Pack struct {
	ID         string
	Extensions []string
}

var registry []Pack

func init() {
	registry = []Pack{
		{ID: "go", Extensions: []string{".go"}},
		{ID: "python", Extensions: []string{".py", ".pyw"}},
		{ID: "javascript", Extensions: []string{".js", ".jsx", ".mjs", ".cjs"}},
		{ID: "typescript", Extensions: []string{".ts"}},
		{ID: "tsx", Extensions: []string{".tsx"}},
		{ID: "rust", Extensions: []string{".rs"}},
		{ID: "java", Extensions: []string{".java"}},
		{ID: "csharp", Extensions: []string{".cs"}},
		{ID: "kotlin", Extensions: []string{".kt", ".kts"}},
		{ID: "cpp", Extensions: []string{".cpp", ".cc", ".cxx", ".h", ".hpp", ".hh"}},
		{ID: "ruby", Extensions: []string{".rb"}},
		{ID: "php", Extensions: []string{".php"}},
		{ID: "swift", Extensions: []string{".swift"}},
		{ID: "scala", Extensions: []string{".scala"}},
		{ID: "vue", Extensions: []string{".vue"}},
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
