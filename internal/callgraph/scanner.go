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

// Bundled or generated output: large, effectively single-line, and of no value
// to a symbol index.
var minifiedSuffixes = []string{
	".min.js", ".min.mjs", ".min.cjs", ".min.css",
	".bundle.js", ".bundle.css", ".js.map", ".css.map",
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
	lower := strings.ToLower(base)
	// filepath.Ext("app.min.js") is ".js", so a multi-part suffix has to be
	// matched against the file name itself.
	for _, suffix := range minifiedSuffixes {
		if strings.HasSuffix(lower, suffix) {
			return false
		}
	}
	// Test files are indexed deliberately. Excluding them made any helper used
	// only by tests look completely unreferenced, which is precisely the false
	// positive a dead-code report must not make. Their own declarations are
	// flagged as test symbols downstream instead of being dropped here.
	if matched, _ := filepath.Match("*.lock", lower); matched {
		return false
	}
	return true
}

// IsTestPath reports whether a path holds test code. References from tests count
// as real uses, but declarations in tests are not workspace API.
func IsTestPath(path string) bool {
	slashed := strings.ToLower(filepath.ToSlash(path))
	base := slashed
	if i := strings.LastIndex(base, "/"); i >= 0 {
		base = base[i+1:]
	}
	switch {
	case strings.HasSuffix(base, "_test.go"),
		strings.HasSuffix(base, "_test.py"),
		strings.HasSuffix(base, "_test.rs"),
		strings.HasPrefix(base, "test_"):
		return true
	}
	if strings.Contains(base, ".test.") || strings.Contains(base, ".spec.") {
		return true
	}
	return strings.Contains(slashed, "/__tests__/") || strings.Contains(slashed, "/testdata/")
}
