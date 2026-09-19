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
	"tmp": {}, "temp": {}, "logs": {}, "public": {},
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

// SkipDirs returns the set of directory basenames skipped by source file
// collection. Exported so pipeline.DetectChanges can reuse the same list
// without duplicating it.
func SkipDirs() map[string]struct{} { return skipDirs }

// CollectSourceFiles walks root and returns parseable source file paths (absolute).
func CollectSourceFiles(root string) ([]string, error) {
	var files []string
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if path != root {
				name := d.Name()
				// Skip hidden directories (e.g. .git, .venv, .cache) and
				// well-known generated/vendor dirs to prevent worktree
				// duplicate indexing and wasted parse time.
				if strings.HasPrefix(name, ".") {
					return filepath.SkipDir
				}
				if _, skip := skipDirs[name]; skip {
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
	// A language with neither a hand-written extractor nor a grammar tags query
	// can never produce a symbol, so reading the file is pure waste: 105 of the
	// 172 otherwise-accepted grammars fall in that bucket.
	if !yieldsSymbols(entry) {
		return false
	}

	if matched, _ := filepath.Match("*.lock", lower); matched {
		return false
	}
	// Test files are accepted deliberately. Excluding them made any helper used
	// only by tests look completely unreferenced, which is precisely the false
	// positive a dead-code report must not make. Their own declarations are
	// flagged as test symbols downstream instead of being dropped here.
	return true
}

// customExtractorLangs have a hand-written extractor in this package, so they are
// always worth reading regardless of what the grammar ships.
var customExtractorLangs = map[string]struct{}{
	"go": {}, "python": {}, "javascript": {}, "typescript": {}, "tsx": {},
	"rust": {}, "java": {},
}

// yieldsSymbols reports whether extraction can produce anything for a language.
func yieldsSymbols(entry *grammars.LangEntry) bool {
	if entry == nil {
		return false
	}
	if _, ok := customExtractorLangs[entry.Name]; ok {
		return true
	}
	return strings.TrimSpace(grammars.ResolveTagsQuery(*entry)) != ""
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
