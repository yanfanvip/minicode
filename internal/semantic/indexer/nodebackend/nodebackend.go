// Package nodebackend indexes TypeScript and JavaScript with the TypeScript
// compiler.
//
// One backend covers both languages: allowJs makes the same checker walk .js
// files, and its inference there is still far better than reading syntax alone.
//
// The helper is embedded in the binary and written to a temp file at run time, so
// nothing needs installing on the target machine beyond Node itself. What it
// cannot supply is the project's own dependencies: without them the compiler
// resolves no third-party types, which is reported as degraded rather than passed
// off as a complete answer.
package nodebackend

import (
	"bytes"
	"context"
	"embed"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/prasenjeet-symon/minicode/internal/semantic/indexer/backend"
)

//go:embed index.js
var helperFS embed.FS

// minNodeMajor is the floor the TypeScript compiler API needs.
const minNodeMajor = 16

// analysisTimeout bounds a run. Type-checking a large project is slow, and a
// hung subprocess must not stall indexing.
const analysisTimeout = 4 * time.Minute

// Available reports whether Node and at least one analysable TS/JS project exist.
func Available(dir string) backend.Availability {
	if _, err := exec.LookPath("node"); err != nil {
		return backend.Availability{Reason: "node 未在 PATH 中，无法调用 TypeScript 编译器"}
	}
	// Checked up front: an old Node fails deep inside the helper with a syntax
	// error, which tells the user nothing about what to fix.
	if major, minor, ok := backend.ToolVersion("node", "--version"); ok &&
		!backend.AtLeast(major, minor, minNodeMajor, 0) {
		return backend.Availability{
			Reason: fmt.Sprintf("node %d.%d 过旧，TypeScript 编译器需要 %d 以上", major, minor, minNodeMajor),
		}
	}
	if !hasSources(dir) {
		return backend.Availability{Reason: "未找到 TypeScript/JavaScript 源文件"}
	}
	if len(discoverProjects(dir)) == 0 {
		return backend.Availability{
			Reason: "未找到已安装 typescript 的项目：请先执行 npm install，否则第三方类型无法解析",
		}
	}
	return backend.Availability{OK: true}
}

// projectDepth bounds the search for nested projects. A monorepo keeps its web
// project a level or two down, but scanning arbitrarily deep would wander into
// fixtures and vendored trees.
const projectDepth = 3

// discoverProjects finds every directory owning an installed TypeScript.
//
// Searching only upward from the indexed directory was wrong for a monorepo: this
// repository keeps its frontend in web/, so indexing the root found no compiler and
// the backend reported itself unavailable even though the project was right there.
func discoverProjects(dir string) []string {
	var out []string
	seen := map[string]struct{}{}

	add := func(d string) {
		if _, dup := seen[d]; dup {
			return
		}
		if _, err := os.Stat(filepath.Join(d, "node_modules", "typescript", "package.json")); err != nil {
			return
		}
		seen[d] = struct{}{}
		out = append(out, d)
	}

	// The directory itself, or an ancestor owning the dependency tree.
	for d := dir; ; {
		add(d)
		parent := filepath.Dir(d)
		if parent == d {
			break
		}
		d = parent
	}

	// Nested projects, bounded.
	var walk func(d string, depth int)
	walk = func(d string, depth int) {
		if depth > projectDepth {
			return
		}
		entries, err := os.ReadDir(d)
		if err != nil {
			return
		}
		for _, e := range entries {
			if !e.IsDir() {
				continue
			}
			name := e.Name()
			if strings.HasPrefix(name, ".") {
				continue
			}
			if _, skip := skipDirs[name]; skip {
				continue
			}
			child := filepath.Join(d, name)
			add(child)
			walk(child, depth+1)
		}
	}
	walk(dir, 1)

	// Deepest first: a root that merely contains a project must not claim its files.
	sort.Slice(out, func(i, j int) bool { return len(out[i]) > len(out[j]) })
	return out
}

var skipDirs = map[string]struct{}{
	"node_modules": {}, "dist": {}, "build": {}, "out": {}, "coverage": {},
	".next": {}, ".nuxt": {}, ".cache": {}, "vendor": {}, ".minicode": {},
	"testdata": {},
}

func hasSources(dir string) bool {
	found := false
	skip := map[string]struct{}{
		"node_modules": {}, ".git": {}, "dist": {}, "build": {}, "out": {},
		"coverage": {}, ".next": {}, ".nuxt": {}, ".cache": {}, ".minicode": {},
	}
	_ = filepath.WalkDir(dir, func(p string, d os.DirEntry, err error) error {
		if err != nil || found {
			return nil
		}
		if d.IsDir() {
			if _, bad := skip[d.Name()]; bad {
				return filepath.SkipDir
			}
			return nil
		}
		switch filepath.Ext(p) {
		case ".ts", ".tsx", ".js", ".jsx", ".mjs", ".cjs", ".mts", ".cts":
			found = true
		}
		return nil
	})
	return found
}

// Index analyses every discovered project and merges the results, rebasing each
// onto the indexed directory so all facts share one root.
func Index(ctx context.Context, dir string) (*backend.Result, error) {
	projects := discoverProjects(dir)
	if len(projects) == 0 {
		return nil, fmt.Errorf("未找到已安装 typescript 的项目")
	}
	script, cleanup, err := writeHelper()
	if err != nil {
		return nil, err
	}
	defer cleanup()

	merged := &backend.Result{Language: "typescript"}
	claimed := map[string]struct{}{}

	for _, proj := range projects {
		if ctx.Err() != nil {
			merged.Degraded = true
			merged.Errors = append(merged.Errors, "分析超时，覆盖不完整")
			break
		}
		res, runErr := runHelper(ctx, script, proj)
		if runErr != nil {
			merged.Degraded = true
			if len(merged.Errors) < 20 {
				merged.Errors = append(merged.Errors, runErr.Error())
			}
			continue
		}
		rebase(dir, proj, res, merged, claimed)
	}
	if len(merged.Symbols) == 0 {
		return merged, fmt.Errorf("TypeScript 分析未产出符号")
	}
	return merged, nil
}

func runHelper(ctx context.Context, script, projectDir string) (*backend.Result, error) {
	ctx, cancel := context.WithTimeout(ctx, analysisTimeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, "node", script, projectDir)
	cmd.Dir = projectDir
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		if ctx.Err() == context.DeadlineExceeded {
			return nil, fmt.Errorf("TypeScript 分析超时（%s）", analysisTimeout)
		}
		return nil, fmt.Errorf("node helper 失败: %w: %s", err, truncate(stderr.String(), 300))
	}
	var res backend.Result
	if err := json.Unmarshal(stdout.Bytes(), &res); err != nil {
		return nil, fmt.Errorf("解析 node helper 输出失败: %w", err)
	}
	return &res, nil
}

// rebase moves one project results into the indexed directory frame. A file already
// claimed by a nested project is skipped, so an outer project that merely contains
// it cannot overwrite the more specific analysis.
func rebase(root, projectDir string, res, merged *backend.Result, claimed map[string]struct{}) {
	prefix := ""
	if rel, err := filepath.Rel(root, projectDir); err == nil && rel != "." && !strings.HasPrefix(rel, "..") {
		prefix = filepath.ToSlash(rel) + "/"
	}
	fix := func(p string) string { return prefix + p }

	fresh := map[string]struct{}{}
	for _, f := range res.Files {
		full := fix(f)
		if _, dup := claimed[full]; dup {
			continue
		}
		claimed[full] = struct{}{}
		fresh[f] = struct{}{}
		merged.Files = append(merged.Files, full)
	}
	if len(fresh) == 0 {
		return
	}
	keep := func(f string) bool { _, ok := fresh[f]; return ok }

	for _, sym := range res.Symbols {
		if !keep(sym.FilePath) {
			continue
		}
		sym.FilePath = fix(sym.FilePath)
		sym.Package = fix(sym.Package)
		merged.Symbols = append(merged.Symbols, sym)
	}
	for _, r := range res.References {
		if !keep(r.FilePath) {
			continue
		}
		r.FilePath = fix(r.FilePath)
		r.FromPackage = fix(r.FromPackage)
		r.ToPackage = fix(r.ToPackage)
		merged.References = append(merged.References, r)
	}
	for _, im := range res.Implementations {
		im.TypePackage = fix(im.TypePackage)
		im.IfacePackage = fix(im.IfacePackage)
		merged.Implementations = append(merged.Implementations, im)
	}
	if res.Degraded {
		merged.Degraded = true
	}
	for _, e := range res.Errors {
		if len(merged.Errors) < 20 {
			merged.Errors = append(merged.Errors, e)
		}
	}
}

// writeHelper materialises the embedded script. Node needs a real file path, and
// keeping the script in the binary is what makes this backend need no install.
func writeHelper() (string, func(), error) {
	data, err := helperFS.ReadFile("index.js")
	if err != nil {
		return "", func() {}, err
	}
	tmp, err := os.MkdirTemp("", "minicode-ts-*")
	if err != nil {
		return "", func() {}, err
	}
	path := filepath.Join(tmp, "index.js")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		os.RemoveAll(tmp)
		return "", func() {}, err
	}
	return path, func() { os.RemoveAll(tmp) }, nil
}

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "..."
}
