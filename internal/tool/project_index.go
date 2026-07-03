package tool

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"sort"
	"strings"

	"github.com/prasenjeet-symon/minicode/internal/docindex"
)

const (
	defaultProjectTreeMaxDepth = 3
	maxFilesPerDir             = 20
)

// ProjectIndexTool returns a labeled directory tree of indexed text/code files
// in the session directory, so the agent can navigate the project by topic
// without knowing file paths upfront.
type ProjectIndexTool struct {
	Store *docindex.Store
}

func NewProjectIndexTool(store *docindex.Store) ProjectIndexTool {
	return ProjectIndexTool{Store: store}
}

func (ProjectIndexTool) ID() string { return "codebase_map" }

func (ProjectIndexTool) Description() string {
	return "Return an ASCII directory tree of indexed text and code files (default max_depth=3, max 20 files per folder). Each file line may include topic labels in [brackets]. Use subdir to scope results (e.g. \"internal/auth\"). Call again with subdir on a collapsed directory, or max_depth=0 for the full tree."
}

func (ProjectIndexTool) Parameters() json.RawMessage {
	return json.RawMessage(`{
		"type": "object",
		"properties": {
			"subdir": {
				"type": "string",
				"description": "Optional subdirectory path relative to the project root (e.g. \"internal/auth\"). Scopes results to that folder and its children. Omit to return the full project index."
			},
			"max_depth": {
				"type": "integer",
				"description": "Maximum directory depth to expand (default 3). Depth 1 = direct children of root. Deeper content is summarized as \"… (+N files, M subdirs)\". Set to 0 for unlimited depth."
			}
		}
	}`)
}

func (t ProjectIndexTool) Execute(_ context.Context, args json.RawMessage, tctx Context) (Result, error) {
	if t.Store == nil {
		return Result{Title: "Project Index", Output: "Doc index store is not available — run Index Docs first to build the project index"}, nil
	}
	var params struct {
		Subdir   string `json:"subdir"`
		Path     string `json:"path"`
		MaxDepth *int   `json:"max_depth"`
	}
	if args != nil {
		_ = json.Unmarshal(args, &params)
	}
	if params.Subdir == "" && params.Path != "" {
		params.Subdir = subdirFromPath(params.Path, tctx.SessionDir)
	}
	maxDepth := resolveProjectTreeMaxDepth(params.MaxDepth)

	prefix := tctx.SessionDir
	title := "Project Index"
	rootLabel := filepath.Base(tctx.SessionDir)
	if rootLabel == "" || rootLabel == "." {
		rootLabel = "."
	}
	if params.Subdir != "" {
		prefix = filepath.Join(tctx.SessionDir, filepath.FromSlash(params.Subdir))
		title = fmt.Sprintf("Project Index / %s", params.Subdir)
		rootLabel = filepath.ToSlash(params.Subdir)
	}

	entries, err := t.Store.ListTextFiles(prefix)
	if err != nil {
		return Result{}, fmt.Errorf("list text files: %w", err)
	}
	if len(entries) == 0 {
		msg := "no indexed files found — run Index Docs first to build the project index"
		if params.Subdir != "" {
			msg = fmt.Sprintf("no indexed files found under %q", params.Subdir)
		}
		return Result{Title: title, Output: msg}, nil
	}

	tree := buildProjectTree(tctx.SessionDir, entries)
	out := formatProjectTreeText(rootLabel, tree, maxDepth)

	return Result{
		Title:  fmt.Sprintf("%s (%d files)", title, len(entries)),
		Output: out,
	}, nil
}

func resolveProjectTreeMaxDepth(p *int) int {
	if p == nil {
		return defaultProjectTreeMaxDepth
	}
	if *p <= 0 {
		return 0 // unlimited
	}
	return *p
}

// subdirFromPath maps an absolute or workspace-relative path to a subdir parameter.
func subdirFromPath(path, sessionDir string) string {
	path = filepath.Clean(path)
	if filepath.IsAbs(path) {
		if rel, err := filepath.Rel(sessionDir, path); err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return filepath.ToSlash(rel)
		}
		return filepath.ToSlash(path)
	}
	return filepath.ToSlash(path)
}

// buildProjectTree converts a flat list of indexed entries into a nested
// folder/file tree. Each file leaf is the array of labels for that file.
func buildProjectTree(baseDir string, entries []*docindex.PageEntry) map[string]any {
	root := make(map[string]any)
	for _, e := range entries {
		rel, err := filepath.Rel(baseDir, e.DocPath)
		if err != nil {
			rel = e.DocPath
		}
		parts := strings.Split(filepath.ToSlash(rel), "/")

		node := root
		for _, part := range parts[:len(parts)-1] {
			child, ok := node[part]
			if !ok {
				child = make(map[string]any)
				node[part] = child
			}
			node = child.(map[string]any)
		}

		labels := e.Labels
		if labels == nil {
			labels = []string{}
		}
		node[parts[len(parts)-1]] = labels
	}
	return root
}

type treeRenderState struct {
	truncated bool // depth limit hit
	compacted bool // file count limit hit in some folder
}

// formatProjectTreeText renders a nested map tree as an ASCII directory tree.
// maxDepth 0 = unlimited; otherwise depth is counted from direct children of root (1-based).
func formatProjectTreeText(rootLabel string, root map[string]any, maxDepth int) string {
	var sb strings.Builder
	state := &treeRenderState{}
	sb.WriteString("| ")
	sb.WriteString(rootLabel)
	sb.WriteByte('\n')
	writeProjectTreeNodes(&sb, root, 1, maxDepth, state, "")
	if state.compacted {
		sb.WriteString(fmt.Sprintf("(Folders list at most %d files — use subdir on a folder for the full listing)\n", maxFilesPerDir))
	}
	if state.truncated && maxDepth > 0 {
		sb.WriteString(fmt.Sprintf("(Tree truncated at depth %d — use subdir on a folder or max_depth=0 for more)\n", maxDepth))
	}
	return strings.TrimRight(sb.String(), "\n") + "\n"
}

func writeProjectTreeNodes(sb *strings.Builder, node map[string]any, depth, maxDepth int, state *treeRenderState, relPath string) {
	fileKeys, dirKeys := splitTreeKeys(node)

	filesToShow := fileKeys
	hiddenFiles := 0
	if len(fileKeys) > maxFilesPerDir {
		filesToShow = fileKeys[:maxFilesPerDir]
		hiddenFiles = len(fileKeys) - maxFilesPerDir
	}

	for _, name := range filesToShow {
		if maxDepth > 0 && depth >= maxDepth {
			state.truncated = true
			continue
		}
		writeFileLine(sb, name, node[name], depth)
	}
	if hiddenFiles > 0 {
		writeHiddenFilesLine(sb, depth, relPath, hiddenFiles)
		state.compacted = true
	}

	for _, name := range dirKeys {
		child := node[name].(map[string]any)
		childPath := name
		if relPath != "" {
			childPath = relPath + "/" + name
		}
		if maxDepth > 0 && depth >= maxDepth {
			writeCollapsedDirLine(sb, name, depth, child, state)
			continue
		}
		if maxDepth > 0 && depth+1 >= maxDepth {
			writeShallowDirLine(sb, name, depth, child, state)
			continue
		}
		sb.WriteString(treeLinePrefix(depth))
		sb.WriteString(name)
		sb.WriteByte('\n')
		writeProjectTreeNodes(sb, child, depth+1, maxDepth, state, childPath)
	}
}

func writeFileLine(sb *strings.Builder, name string, val any, depth int) {
	sb.WriteString(treeLinePrefix(depth))
	sb.WriteString(name)
	if labels, ok := val.([]string); ok && len(labels) > 0 {
		sb.WriteString("  [")
		sb.WriteString(strings.Join(labels, ", "))
		sb.WriteByte(']')
	}
	sb.WriteByte('\n')
}

func writeHiddenFilesLine(sb *strings.Builder, depth int, relPath string, hiddenFiles int) {
	sb.WriteString(treeLinePrefix(depth))
	sb.WriteString("… (+")
	sb.WriteString(fmt.Sprintf("%d", hiddenFiles))
	sb.WriteString(" more files")
	if relPath != "" {
		sb.WriteString(` — use subdir="`)
		sb.WriteString(relPath)
		sb.WriteByte('"')
	}
	sb.WriteString(")\n")
}

func writeCollapsedDirLine(sb *strings.Builder, name string, depth int, child map[string]any, state *treeRenderState) {
	sb.WriteString(treeLinePrefix(depth))
	sb.WriteString(name)
	if files, subdirs := countProjectTreeSubtree(child); files > 0 || subdirs > 0 {
		sb.WriteString(formatSubtreeSummary(files, subdirs))
		state.truncated = true
	}
	sb.WriteByte('\n')
}

// writeShallowDirLine renders a directory whose children sit at maxDepth:
// files are folded into the summary; nested dirs appear one level deeper with their own summary.
func writeShallowDirLine(sb *strings.Builder, name string, depth int, child map[string]any, state *treeRenderState) {
	var hiddenFiles int
	for _, key := range sortedTreeKeys(child) {
		if _, isDir := child[key].(map[string]any); !isDir {
			hiddenFiles++
			state.truncated = true
		}
	}
	sb.WriteString(treeLinePrefix(depth))
	sb.WriteString(name)
	if hiddenFiles > 0 {
		sb.WriteString(formatSubtreeSummary(hiddenFiles, 0))
	}
	sb.WriteByte('\n')
	for _, key := range sortedTreeKeys(child) {
		sub, isDir := child[key].(map[string]any)
		if !isDir {
			continue
		}
		writeCollapsedDirLine(sb, key, depth+1, sub, state)
	}
}

func countProjectTreeSubtree(node map[string]any) (files, subdirs int) {
	for _, v := range node {
		if child, ok := v.(map[string]any); ok {
			subdirs++
			f, d := countProjectTreeSubtree(child)
			files += f
			subdirs += d
		} else {
			files++
		}
	}
	return files, subdirs
}

func formatSubtreeSummary(files, subdirs int) string {
	var parts []string
	if files > 0 {
		parts = append(parts, fmt.Sprintf("%d files", files))
	}
	if subdirs > 0 {
		parts = append(parts, fmt.Sprintf("%d subdirs", subdirs))
	}
	if len(parts) == 0 {
		return ""
	}
	return "  … (+" + strings.Join(parts, ", ") + " below)"
}

// treeLinePrefix returns the marker for a tree line at the given depth (1-based).
// depth 1 → "|-- ", depth 2 → "|--|-- ", etc.
func treeLinePrefix(depth int) string {
	if depth <= 0 {
		return ""
	}
	var b strings.Builder
	b.WriteByte('|')
	for i := 0; i < depth; i++ {
		if i > 0 {
			b.WriteByte('|')
		}
		b.WriteString("--")
	}
	b.WriteByte(' ')
	return b.String()
}

func splitTreeKeys(node map[string]any) (files, dirs []string) {
	for k, v := range node {
		if _, ok := v.(map[string]any); ok {
			dirs = append(dirs, k)
		} else {
			files = append(files, k)
		}
	}
	sort.Strings(files)
	sort.Strings(dirs)
	return files, dirs
}

func sortedTreeKeys(node map[string]any) []string {
	files, dirs := splitTreeKeys(node)
	return append(files, dirs...)
}
