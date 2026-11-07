package files

import (
	"path/filepath"
	"strings"
)

var extToLanguage = map[string]string{
	".go":         "go",
	".ts":         "typescript",
	".tsx":        "typescript",
	".js":         "javascript",
	".jsx":        "javascript",
	".py":         "python",
	".rs":         "rust",
	".java":       "java",
	".c":          "c",
	".h":          "c",
	".cpp":        "cpp",
	".hpp":        "cpp",
	".cs":         "csharp",
	".rb":         "ruby",
	".php":        "php",
	".swift":      "swift",
	".kt":         "kotlin",
	".scala":      "scala",
	".sql":        "sql",
	".sh":         "bash",
	".bash":       "bash",
	".zsh":        "bash",
	".yaml":       "yaml",
	".yml":        "yaml",
	".json":       "json",
	".xml":        "xml",
	".html":       "xml",
	".htm":        "xml",
	".css":        "css",
	".scss":       "scss",
	".md":         "markdown",
	".toml":       "ini",
	".ini":        "ini",
	".dockerfile": "dockerfile",
	".vue":        "xml",
	".lua":        "lua",
	".r":          "r",
	".tex":        "latex",
}

// LanguageFromPath returns a highlight.js language id for the given file path.
func LanguageFromPath(path string) string {
	base := strings.ToLower(filepath.Base(path))
	if base == "dockerfile" {
		return "dockerfile"
	}
	ext := strings.ToLower(filepath.Ext(path))
	if lang, ok := extToLanguage[ext]; ok {
		return lang
	}
	return "plaintext"
}
