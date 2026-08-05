// Package pybackend indexes Python using the standard library only.
//
// CPython ships `symtable`, its own symbol-table builder, so scope and binding are
// authoritative rather than inferred from syntax. It does not ship a type checker,
// so there is no type information: `Store().save()` is not resolved to
// Store.save. That gap is left empty rather than guessed at.
//
// Nothing here executes the analysed code - `ast` and `symtable` only parse - so
// pointing this at an unfamiliar repository is safe.
package pybackend

import (
	"bytes"
	"context"
	"embed"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/prasenjeet-symon/minicode/internal/semantic/indexer/backend"
)

//go:embed helper.py
var helperFS embed.FS

const analysisTimeout = 3 * time.Minute

// The helper relies on ast/symtable behaviour and syntax from Python 3.
const (
	minPyMajor = 3
	minPyMinor = 8
)

// interpreters are tried in order. python3 is preferred because a bare `python`
// may still be Python 2 on some systems, and the helper needs 3.
var interpreters = []string{"python3", "python"}

// Available reports whether a usable interpreter and Python sources both exist.
func Available(dir string) backend.Availability {
	interp := findInterpreter()
	if interp == "" {
		return backend.Availability{Reason: "未找到 python3/python，无法进行作用域分析"}
	}
	// Checked up front: the helper uses modern syntax, so Python 2 would fail with a
	// parse error that says nothing about the real problem.
	if major, minor, ok := backend.ToolVersion(interp, "--version"); ok &&
		!backend.AtLeast(major, minor, minPyMajor, minPyMinor) {
		return backend.Availability{
			Reason: fmt.Sprintf("python %d.%d 过旧，作用域分析需要 %d.%d 以上",
				major, minor, minPyMajor, minPyMinor),
		}
	}
	if !hasSources(dir) {
		return backend.Availability{Reason: "未找到 .py 源文件"}
	}
	return backend.Availability{OK: true}
}

func findInterpreter() string {
	for _, name := range interpreters {
		if p, err := exec.LookPath(name); err == nil {
			return p
		}
	}
	return ""
}

func hasSources(dir string) bool {
	found := false
	skip := map[string]struct{}{
		"node_modules": {}, ".git": {}, "dist": {}, "build": {}, "__pycache__": {},
		".venv": {}, "venv": {}, "env": {}, ".minicode": {}, "site-packages": {},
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
		if filepath.Ext(p) == ".py" {
			found = true
		}
		return nil
	})
	return found
}

// Index runs the embedded helper and parses its output.
func Index(ctx context.Context, dir string) (*backend.Result, error) {
	interp := findInterpreter()
	if interp == "" {
		return nil, fmt.Errorf("未找到 python 解释器")
	}
	script, cleanup, err := writeHelper()
	if err != nil {
		return nil, err
	}
	defer cleanup()

	ctx, cancel := context.WithTimeout(ctx, analysisTimeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, interp, script, dir)
	cmd.Dir = dir
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr

	if err := cmd.Run(); err != nil {
		if ctx.Err() == context.DeadlineExceeded {
			return nil, fmt.Errorf("Python 分析超时（%s）", analysisTimeout)
		}
		return nil, fmt.Errorf("python helper 失败: %w: %s", err, truncate(stderr.String(), 300))
	}

	var res backend.Result
	if err := json.Unmarshal(stdout.Bytes(), &res); err != nil {
		return nil, fmt.Errorf("解析 python helper 输出失败: %w", err)
	}
	if res.Language == "" {
		res.Language = "python"
	}
	return &res, nil
}

func writeHelper() (string, func(), error) {
	data, err := helperFS.ReadFile("helper.py")
	if err != nil {
		return "", func() {}, err
	}
	tmp, err := os.MkdirTemp("", "minicode-py-*")
	if err != nil {
		return "", func() {}, err
	}
	path := filepath.Join(tmp, "helper.py")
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
