package semantic

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Unused dependency detection.
//
// This analysis compares imports recorded in the semantic index against the
// module's dependency declarations (go.mod, package.json) to find declared
// but never imported dependencies.

// UnusedDepFinding is one declared-but-unused dependency.
type UnusedDepFinding struct {
	Module     string `json:"module"`
	DeclaredIn string `json:"declaredIn"`
	Reason     string `json:"reason"`
}

// UnusedDepResult is the full report.
type UnusedDepResult struct {
	Findings      []UnusedDepFinding `json:"findings"`
	TotalDeclared int                `json:"totalDeclared"`
	TotalUsed     int                `json:"totalUsed"`
	Limitations   []string           `json:"limitations"`
}

// findGoModDir returns the directory containing the nearest go.mod, searching
// from the requested directory through its ancestors. It returns an empty
// string when no go.mod is found.
func findGoModDir(directory string) string {
	if directory == "" {
		return ""
	}
	dir, err := filepath.Abs(directory)
	if err != nil {
		return ""
	}
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return ""
		}
		dir = parent
	}
}

var unusedDepLimitations = []string{
	"仅检测直接导入的依赖，不分析传递依赖",
	"不检测 go.mod 中 replace 指令指向的本地替换",
	"import 使用别名时可能被误判为未使用",
	"部分依赖可能仅在 build tag 条件下使用",
	"仅支持 Go (go.mod) 和 Node.js (package.json) 项目",
}

// UnusedDeps analyzes the workspace for declared but unused dependencies.
func (e *Engine) UnusedDeps(ctx context.Context, directory string) (*UnusedDepResult, error) {
	if e.Index == nil {
		return nil, fmt.Errorf("semantic index unavailable")
	}

	res := &UnusedDepResult{Limitations: unusedDepLimitations}

	// Load all imports from the semantic index
	pkgImports, err := e.Index.LoadPackageImports(directory)
	if err != nil {
		return nil, fmt.Errorf("load package imports: %w", err)
	}

	// Collect all unique import paths used across the workspace
	usedImports := make(map[string]bool)
	for _, imports := range pkgImports {
		for _, imp := range imports {
			usedImports[imp] = true
		}
	}
	res.TotalUsed = len(usedImports)

	// Also collect all symbols' packages to find indirect module usage
	allSymbols, err := e.Index.ListSymbolsByDirectory(directory, "", "")
	if err == nil {
		for _, sym := range allSymbols {
			if sym.Package != "" {
				// The package itself is "used" by being defined
				usedImports[sym.Package] = true
			}
		}
	}

	// Try to read go.mod for Go projects, searching parent directories when
	// the workspace root itself does not contain go.mod.
	goModDir := findGoModDir(directory)
	goModDeps := parseGoModDeps(goModDir)
	if len(goModDeps) > 0 {
		absDirectory, absErr := filepath.Abs(directory)
		if absErr == nil && goModDir != absDirectory {
			res.Limitations = append(res.Limitations, fmt.Sprintf("未在请求目录找到 go.mod，已分析上级模块目录中的依赖：%s", goModDir))
		}
		res.TotalDeclared = len(goModDeps)
		for _, dep := range goModDeps {
			if ctx.Err() != nil {
				return res, ctx.Err()
			}
			if !isModuleUsed(dep, usedImports) {
				res.Findings = append(res.Findings, UnusedDepFinding{
					Module:     dep,
					DeclaredIn: "go.mod",
					Reason:     "在整个工作区中未发现任何文件导入此依赖",
				})
			}
		}
	}

	// Try to read package.json for JS/TS projects
	pkgJsonDeps := parsePackageJsonDeps(directory)
	if len(pkgJsonDeps) > 0 {
		res.TotalDeclared += len(pkgJsonDeps)
		for _, dep := range pkgJsonDeps {
			if ctx.Err() != nil {
				return res, ctx.Err()
			}
			if !isModuleUsed(dep, usedImports) {
				res.Findings = append(res.Findings, UnusedDepFinding{
					Module:     dep,
					DeclaredIn: "package.json",
					Reason:     "在整个工作区中未发现任何文件导入此依赖",
				})
			}
		}
	}

	return res, nil
}

// isModuleUsed checks if a module is directly imported or is a prefix of any used import.
func isModuleUsed(mod string, used map[string]bool) bool {
	if used[mod] {
		return true
	}
	for usedImp := range used {
		if strings.HasPrefix(usedImp, mod+"/") {
			return true
		}
	}
	return false
}

// parseGoModDeps reads go.mod and extracts direct dependencies.
func parseGoModDeps(directory string) []string {
	if directory == "" {
		return nil
	}
	path := filepath.Join(directory, "go.mod")
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}

	var deps []string
	inRequire := false
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "//") || strings.HasPrefix(line, "module ") {
			continue
		}
		if line == "require (" {
			inRequire = true
			continue
		}
		if inRequire && line == ")" {
			inRequire = false
			continue
		}
		if strings.HasPrefix(line, "require ") {
			parts := strings.Fields(line)
			if len(parts) >= 2 {
				deps = append(deps, parts[1])
			}
			continue
		}
		if inRequire {
			parts := strings.Fields(line)
			if len(parts) >= 1 && !strings.HasPrefix(parts[0], "//") {
				deps = append(deps, parts[0])
			}
		}
	}

	// Filter: skip local paths and paths without dots (likely stdlib or invalid)
	var filtered []string
	for _, d := range deps {
		if strings.Contains(d, "/../") || strings.HasPrefix(d, ".") || strings.HasPrefix(d, "/") {
			continue
		}
		filtered = append(filtered, d)
	}
	return filtered
}

// parsePackageJsonDeps reads package.json and extracts dependency names.
func parsePackageJsonDeps(directory string) []string {
	path := filepath.Join(directory, "package.json")
	data, err := os.ReadFile(path)
	if err != nil {
		return nil
	}

	var pkg struct {
		Dependencies    map[string]string `json:"dependencies"`
		DevDependencies map[string]string `json:"devDependencies"`
	}
	if err := json.Unmarshal(data, &pkg); err != nil {
		return nil
	}

	var deps []string
	for name := range pkg.Dependencies {
		deps = append(deps, name)
	}
	for name := range pkg.DevDependencies {
		deps = append(deps, name)
	}
	return deps
}
