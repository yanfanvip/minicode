package callgraph

import (
	"io/fs"
	"path/filepath"
	"strings"

	"github.com/odvcencio/gotreesitter/grammars"
)

var skipDirs = map[string]struct{}{
	"node_modules": {}, "vendor": {}, ".git": {}, "dist": {}, "build": {},
	"out": {}, "target": {}, "__pycache__": {}, ".venv": {}, "venv": {},
	"env": {}, "coverage": {}, ".next": {}, ".nuxt": {}, ".cache": {}, ".minicode": {},
	"tmp": {}, "temp": {}, "logs": {},
}

var excludedExtractLangs = map[string]struct{}{
	"markdown": {}, "json": {}, "yaml": {}, "toml": {}, "html": {}, "css": {},
	"scss": {}, "sql": {}, "dotenv": {}, "ini": {}, "properties": {}, "xml": {},
	"dockerfile": {}, "make": {}, "cmake": {}, "protobuf": {}, "graphql": {},
}

// CollectSourceFiles walks root and returns parseable source file paths (absolute).
func CollectSourceFiles(root string) ([]string, error) {
	var files []string
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if path != root {
				if _, skip := skipDirs[d.Name()]; skip {
					return filepath.SkipDir
				}
			}
			return nil
		}
		if !IsSourceFile(path) {
			return nil
		}
		files = append(files, path)
		return nil
	})
	return files, err
}

// IsSourceFile reports whether path is a parsable project source file.
func IsSourceFile(path string) bool {
	base := filepath.Base(path)
	if strings.HasPrefix(base, ".") {
		return false
	}
	entry := grammars.DetectLanguage(path)
	if entry == nil {
		return false
	}
	if _, skip := excludedExtractLangs[entry.Name]; skip {
		return false
	}
	ext := strings.ToLower(filepath.Ext(path))
	switch ext {
	case ".go":
		return !strings.HasSuffix(base, "_test.go")
	case ".min.js", ".min.css":
		return false
	}
	if matched, _ := filepath.Match("*.lock", base); matched {
		return false
	}
	return true
}
