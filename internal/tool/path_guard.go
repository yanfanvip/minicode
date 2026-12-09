package tool

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/prasenjeet-symon/minicode/internal/paths"
)

const minicodeStateErr = "cannot modify .minicode/: it is managed by minicode and must not exist inside task worktrees"

// ResolveSessionPath resolves path against sessionDir when relative.
func ResolveSessionPath(sessionDir, path string) string {
	return ResolveWorkspacePath(sessionDir, "", path)
}

// ResolveWorkspacePath resolves workspace prompt files against projectDir.
func ResolveWorkspacePath(sessionDir, projectDir, path string) string {
	if filepath.IsAbs(path) {
		return filepath.Clean(path)
	}
	if paths.IsWorkspacePromptRelPath(path) {
		root := projectDir
		if root == "" {
			root = sessionDir
		}
		return filepath.Clean(filepath.Join(root, path))
	}
	return filepath.Clean(filepath.Join(sessionDir, path))
}

// maxSubdirProbeRoots caps how many sibling subdirectories a single call may
// probe when a relative path does not resolve directly.
const maxSubdirProbeRoots = 32

// ResolveWorkspacePathRelaxed resolves a relative path like
// ResolveWorkspacePath, but tolerates the two mistakes models commonly make in
// multi-repo workspaces (a session dir whose code lives in a subdirectory):
//
//   - the path omits the subdirectory prefix ("internal/tool/read.go" while the
//     file lives in "<session>/source/internal/tool/read.go");
//   - the path carries a redundant leading component ("source/internal/tool/read.go"
//     while the session dir already is the "source" checkout).
//
// The returned note is non-empty when resolution deviated from the plain join,
// so callers can tell the model the path it used was rewritten.
func ResolveWorkspacePathRelaxed(sessionDir, projectDir, path string) (string, string) {
	direct := ResolveWorkspacePath(sessionDir, projectDir, path)
	if filepath.IsAbs(path) || targetsExist(direct, path) {
		return direct, ""
	}
	// 工作区提示文件（.minicode/AGENT.md）固定落在 projectDir，不做猜测。
	if paths.IsWorkspacePromptRelPath(path) {
		return direct, ""
	}

	parts := splitRelPath(path)

	// 1) Strip redundant leading components that duplicate a root/subdirectory
	//    name, e.g. the session dir already is the "source" checkout but the
	//    path starts with "source/". 单段剩余路径不放宽为「父目录存在」判断，
	//    避免把 "read.go" 这类文件名误配到别处。
	for i := 1; i < len(parts); i++ {
		rest := parts[i:]
		trimmed := filepath.Join(rest...)
		cand := ResolveWorkspacePath(sessionDir, projectDir, trimmed)
		if targetsExist(cand, trimmed) {
			return cand, fmt.Sprintf("已去掉冗余前缀 %q 解析为 %s", filepath.Join(parts[:i]...), cand)
		}
	}

	// 2) Try depth-1 subdirectories of the sandbox roots as alternate roots.
	for _, sub := range subdirCandidateRoots(sessionDir, projectDir) {
		cand := filepath.Clean(filepath.Join(sub.dir, filepath.FromSlash(path)))
		if !targetsExist(cand, path) || !underDir(cand, sub.root) {
			continue
		}
		return cand, fmt.Sprintf("已按子目录 %q 解析为 %s", sub.rel, cand)
	}

	return direct, ""
}

// subdirRoot is an alternate resolution root found below a sandbox root.
type subdirRoot struct {
	dir  string // absolute subdirectory path
	rel  string // subdirectory name relative to its parent
	root string // sandbox root the subdirectory belongs to
}

// subdirCandidateRoots lists depth-1 subdirectories of sessionDir (and of
// projectDir when it differs) as fallback resolution roots.
func subdirCandidateRoots(sessionDir, projectDir string) []subdirRoot {
	var out []subdirRoot
	seen := map[string]bool{}
	for _, root := range []string{sessionDir, projectDir} {
		if root == "" {
			continue
		}
		root = filepath.Clean(root)
		if seen[root] {
			continue
		}
		seen[root] = true
		for _, name := range paths.TopLevelDirs(root, maxSubdirProbeRoots) {
			out = append(out, subdirRoot{
				dir:  filepath.Join(root, strings.TrimSuffix(name, "/")),
				rel:  strings.TrimSuffix(name, "/"),
				root: root,
			})
			if len(out) >= maxSubdirProbeRoots {
				return out
			}
		}
	}
	return out
}

// SubdirHint describes the top-level subdirectory layout of dir for disclosure
// in tool errors and prompts. Empty when dir has no interesting subdirectories.
func SubdirHint(dir string, max int) string {
	return strings.Join(paths.TopLevelDirs(dir, max), " ")
}

// prependPathNote prefixes a resolution note so the model learns the real path
// when the requested one only matched after a rewrite.
func prependPathNote(note, out string) string {
	if note == "" {
		return out
	}
	return "[路径提示] " + note + "\n" + out
}

// pathErrorHint appends path-correction clues to a not-found error: the
// workspace subdirectory layout plus, when the path's own directory is missing,
// the entries of the nearest existing ancestor (models commonly typo a
// directory name such as "internal/tools" vs "internal/tool").
func pathErrorHint(sessionDir, projectDir, absPath string) string {
	var msg string
	if hint := SubdirHint(sessionDir, 8); hint != "" {
		first := strings.SplitN(hint, " ", 2)[0]
		msg = fmt.Sprintf("\n提示: 工作目录 %s 下有一级子目录 %s —— 相对路径需带子目录前缀（如 %s某文件，或改用绝对路径）",
			filepath.Clean(sessionDir), hint, first)
		if pd := filepath.Clean(projectDir); projectDir != "" && pd != filepath.Clean(sessionDir) {
			msg += fmt.Sprintf("；项目根目录 %s", pd)
		}
	}
	if absPath != "" {
		if dir, entries := nearestExistingDir(absPath); dir != "" {
			msg += fmt.Sprintf("\n提示: 路径中的目录不存在，最近存在的上级 %s 下实际有: %s", dir, entries)
		}
	}
	return msg
}

// nearestExistingDir walks up from absPath (at most 4 levels) to the closest
// existing directory and returns it together with its entry names. The deepest
// missing parent is named explicitly so typos are easy to spot.
func nearestExistingDir(absPath string) (string, string) {
	dir := filepath.Dir(filepath.Clean(absPath))
	for i := 0; i < 4; i++ {
		if info, err := os.Stat(dir); err == nil && info.IsDir() {
			entries, err := os.ReadDir(dir)
			if err != nil {
				return "", ""
			}
			var names []string
			for _, e := range entries {
				if strings.HasPrefix(e.Name(), ".") {
					continue
				}
				name := e.Name()
				if e.IsDir() {
					name += "/"
				}
				names = append(names, name)
				if len(names) >= 10 {
					names = append(names, "...")
					break
				}
			}
			if len(names) == 0 {
				return "", ""
			}
			return dir, strings.Join(names, " ")
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", ""
		}
		dir = parent
	}
	return "", ""
}

// splitRelPath splits a relative, slash- or OS-separated path into components,
// dropping "." and empty segments.
func splitRelPath(p string) []string {
	var out []string
	for _, part := range strings.Split(filepath.ToSlash(p), "/") {
		if part == "" || part == "." {
			continue
		}
		out = append(out, part)
	}
	return out
}

// targetsExist reports whether a resolved path can serve the request: it
// exists, or — only for multi-segment relative paths whose parent directory
// exists — it can be created there (write/edit targets, and read typos that
// should surface "file not found" rather than a misleading location).
func targetsExist(abs, rel string) bool {
	if _, err := os.Stat(abs); err == nil {
		return true
	}
	if len(splitRelPath(rel)) < 2 {
		return false
	}
	parent := filepath.Dir(abs)
	if parent == abs {
		return false
	}
	info, err := os.Stat(parent)
	return err == nil && info.IsDir()
}

// GuardWritablePath rejects writes to minicode-managed state directories.
func GuardWritablePath(sessionDir, projectDir, absPath string) error {
	absPath = filepath.Clean(absPath)
	sessionDir = filepath.Clean(sessionDir)

	stateRoot := paths.StateRoot(sessionDir)
	if projectDir != "" {
		stateRoot = paths.StateRoot(projectDir)
	}
	if paths.IsAgentWritableStateFile(stateRoot, absPath) {
		return nil
	}

	nested := filepath.Join(sessionDir, ".minicode")
	if underDir(absPath, nested) {
		return fmt.Errorf("%s", minicodeStateErr)
	}

	if isProtectedStatePath(stateRoot, absPath) {
		return fmt.Errorf("%s", minicodeStateErr)
	}
	return nil
}

// isProtectedStatePath reports whether absPath is under workspace state that
// agents must not modify. Paths under worktrees/ and chain-merges/ are allowed
// because task checkouts live there.
func isProtectedStatePath(stateRoot, absPath string) bool {
	if !underDir(absPath, stateRoot) && absPath != stateRoot {
		return false
	}
	rel, err := filepath.Rel(stateRoot, absPath)
	if err != nil {
		return true
	}
	rel = filepath.ToSlash(rel)
	if rel == "." {
		return true
	}
	if strings.HasPrefix(rel, "worktrees/") || strings.HasPrefix(rel, "chain-merges/") {
		return false
	}
	return true
}

// StripNestedMinicodeInSession removes a nested .minicode directory from a session
// checkout (e.g. after bash commands that may recreate it).
func StripNestedMinicodeInSession(sessionDir string) {
	if sessionDir == "" || !paths.IsTaskWorktreeCheckout(sessionDir) {
		return
	}
	_ = os.RemoveAll(filepath.Join(sessionDir, ".minicode"))
}

func underDir(path, dir string) bool {
	if path == dir {
		return true
	}
	sep := string(filepath.Separator)
	return strings.HasPrefix(path, dir+sep)
}
