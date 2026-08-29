package tool

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"sort"
	"strings"

	"github.com/prasenjeet-symon/minicode/internal/callgraph"
	"github.com/prasenjeet-symon/minicode/internal/docindex"
	"github.com/prasenjeet-symon/minicode/internal/memory"
	"github.com/prasenjeet-symon/minicode/internal/note"
	"github.com/prasenjeet-symon/minicode/internal/orient"
)

const (
	defaultProjectTreeMaxDepth = 2 // 降低默认深度以减少输出大小
	maxFilesPerDir             = 15 // 减少每个目录显示的文件数
)

// ProjectContextOpts wires workspace stores for project_context.
type ProjectContextOpts struct {
	DocStore      *docindex.Store
	Callgraph     *callgraph.Store
	NoteStore     *note.Store
	Memory        func() *memory.Memory
	DocEmbedOK    bool
	CallGraphOn   bool
	DocEmbedModel string
}

// ProjectContextTool unifies project_overview and doc_index_map behind an
// action parameter: overview (default) or doc_tree.
type ProjectContextTool struct {
	ProjectContextOpts
}

func NewProjectContextTool(opts ProjectContextOpts) ProjectContextTool {
	return ProjectContextTool{ProjectContextOpts: opts}
}

func (ProjectContextTool) ID() string { return "project_context" }

func (ProjectContextTool) Description() string {
	return `项目上下文查询，通过 action 参数选择查询方案。
action=overview（默认）：返回项目全能力定向快照——文档索引状态、调用图规模、笔记路径、Agentic Memory 与 embedding 可用性。
action=doc_tree：返回已索引文档文件(.md/.pdf 等)的 ASCII 目录树，不含 .go 源码；源码符号请用 callgraph search。`
}

func (ProjectContextTool) Parameters() json.RawMessage {
	return json.RawMessage(`{
		"type": "object",
		"properties": {
			"action": {
				"type": "string",
				"enum": ["overview", "doc_tree"],
				"description": "查询方案：overview（默认，项目全貌快照）或 doc_tree（已索引文档目录树）"
			},
			"include_notes": {
				"type": "boolean",
				"description": "overview 时是否包含笔记路径列表（默认 true）"
			},
			"subdir": {
				"type": "string",
				"description": "doc_tree 时可选的相对于项目根目录的子目录路径（如 \"documents\"）。省略以返回完整项目索引。"
			},
			"max_depth": {
				"type": "integer",
				"description": "doc_tree 展开的最大目录深度（默认 2）。深度 1 = 根目录的直接子项。设为 0 表示无限制。"
			}
		}
	}`)
}

func (t ProjectContextTool) Execute(ctx context.Context, args json.RawMessage, tctx Context) (Result, error) {
	var params struct {
		Action       *string `json:"action"`
		IncludeNotes *bool   `json:"include_notes"`
		Subdir       string  `json:"subdir"`
		Path         string  `json:"path"`
		MaxDepth     *int    `json:"max_depth"`
	}
	if args != nil {
		_ = json.Unmarshal(args, &params)
	}

	action := "overview"
	if params.Action != nil && *params.Action != "" {
		action = *params.Action
	}

	switch action {
	case "doc_tree":
		return t.executeDocTree(params, tctx)
	default: // "overview"
		return t.executeOverview(params, ctx, tctx)
	}
}

// ---------------------------------------------------------------------------
// overview action (原 project_overview 逻辑)
// ---------------------------------------------------------------------------

func (t ProjectContextTool) executeOverview(params struct {
	Action       *string `json:"action"`
	IncludeNotes *bool   `json:"include_notes"`
	Subdir       string  `json:"subdir"`
	Path         string  `json:"path"`
	MaxDepth     *int    `json:"max_depth"`
}, _ context.Context, tctx Context) (Result, error) {
	includeNotes := true
	if params.IncludeNotes != nil {
		includeNotes = *params.IncludeNotes
	}

	var mem *memory.Memory
	if t.Memory != nil {
		mem = t.Memory()
	}
	memEmbedOK := false
	if mem != nil && mem.Enabled() && mem.Graph != nil && mem.Graph.Embed != nil {
		memEmbedOK = true
	}

	in := orient.Input{
		WorkDir:       tctx.SessionDir,
		ProjectDir:    tctx.ProjectDir,
		SessionID:     string(tctx.SessionID),
		DocStore:      t.DocStore,
		Callgraph:     t.Callgraph,
		NoteStore:     t.NoteStore,
		Memory:        mem,
		DocEmbedOK:    t.DocEmbedOK,
		MemoryEmbedOK: memEmbedOK,
		CallGraphOn:   t.CallGraphOn,
		DocEmbedModel: t.DocEmbedModel,
	}

	out := orient.BuildFull(in)
	if !includeNotes {
		// BuildFull always includes notes; for false, use lite + docs only path
		out = orient.BuildLite(in)
	}

	out = TruncateToolOutput(out, OverviewToolOutputBytes)
	return Result{
		Title:  "项目概览",
		Output: out,
	}, nil
}

// ---------------------------------------------------------------------------
// doc_tree action (原 doc_index_map 逻辑)
// ---------------------------------------------------------------------------

func (t ProjectContextTool) executeDocTree(params struct {
	Action       *string `json:"action"`
	IncludeNotes *bool   `json:"include_notes"`
	Subdir       string  `json:"subdir"`
	Path         string  `json:"path"`
	MaxDepth     *int    `json:"max_depth"`
}, tctx Context) (Result, error) {
	if t.DocStore == nil {
		return Result{Title: "项目索引", Output: "文档索引存储不可用——请先运行「索引文档」来构建项目索引"}, nil
	}
	if params.Subdir == "" && params.Path != "" {
		params.Subdir = subdirFromPath(params.Path, tctx.SessionDir)
	}
	maxDepth := resolveProjectTreeMaxDepth(params.MaxDepth)

	prefix := tctx.SessionDir
	title := "项目索引"
	rootLabel := filepath.Base(tctx.SessionDir)
	if rootLabel == "" || rootLabel == "." {
		rootLabel = "."
	}
	if params.Subdir != "" {
		prefix = filepath.Join(tctx.SessionDir, filepath.FromSlash(params.Subdir))
		title = fmt.Sprintf("项目索引 / %s", params.Subdir)
		rootLabel = filepath.ToSlash(params.Subdir)
	}

	entries, err := t.DocStore.ListDocFiles(prefix)
	if err != nil {
		return Result{}, fmt.Errorf("list text files: %w", err)
	}
	if len(entries) == 0 {
		msg := "未找到已索引文件——请先运行「索引文档」来构建项目索引"
		if params.Subdir != "" {
			msg = fmt.Sprintf("在 %q 下未找到已索引文件", params.Subdir)
		}
		return Result{Title: title, Output: msg}, nil
	}

	tree := buildProjectTree(prefix, entries)
	out := formatProjectTreeText(rootLabel, tree, maxDepth)
	files, _ := countProjectTreeSubtree(tree)

	return Result{
		Title:  fmt.Sprintf("%s（%d 个文件 / %d 节）", title, files, len(entries)),
		Output: TruncateToolOutput(out, MapToolOutputBytes),
	}, nil
}

// ---------------------------------------------------------------------------
// tree rendering helpers (保持原有 doc_index_map 的树构建逻辑)
// ---------------------------------------------------------------------------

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

// fileLeaf aggregates every indexed section of one document into a single tree
// leaf. The store holds one row per section, but a per-section listing costs a
// line (and a repeated path) per heading while telling the agent little that the
// labels do not — and it made maxFilesPerDir silently cap sections, letting one
// long document crowd every sibling file out of its folder.
type fileLeaf struct {
	Sections int
	Labels   []string
}

const maxLeafLabels = 6

// buildProjectTree converts a flat list of indexed entries into a nested
// folder/file tree with one leaf per document.
func buildProjectTree(baseDir string, entries []*docindex.PageEntry) map[string]any {
	root := make(map[string]any)
	seenLabels := make(map[*fileLeaf]map[string]struct{})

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
			dir, ok := child.(map[string]any)
			if !ok {
				// A file and a directory share a name; keep the directory.
				dir = make(map[string]any)
				node[part] = dir
			}
			node = dir
		}

		leafName := parts[len(parts)-1]
		leaf, ok := node[leafName].(*fileLeaf)
		if !ok {
			leaf = &fileLeaf{}
			node[leafName] = leaf
			seenLabels[leaf] = make(map[string]struct{})
		}
		leaf.Sections++
		for _, label := range e.Labels {
			if label == "" || len(leaf.Labels) >= maxLeafLabels {
				continue
			}
			if _, dup := seenLabels[leaf][label]; dup {
				continue
			}
			seenLabels[leaf][label] = struct{}{}
			leaf.Labels = append(leaf.Labels, label)
		}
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
		sb.WriteString(fmt.Sprintf("（文件夹最多显示 %d 个文件——使用 subdir 获取完整列表）\n", maxFilesPerDir))
	}
	if state.truncated && maxDepth > 0 {
		sb.WriteString(fmt.Sprintf("（树在深度 %d 处被截断——使用 subdir 或 max_depth=0 获取更多）\n", maxDepth))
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
		writeFileLine(sb, name, node[name], depth, relPath)
	}
	if hiddenFiles > 0 {
		writeHiddenFilesLine(sb, depth, relPath, hiddenFiles)
		state.compacted = true
	}

	for _, name := range dirKeys {
		child, ok := node[name].(map[string]any)
		if !ok {
			continue
		}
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

func writeFileLine(sb *strings.Builder, name string, val any, depth int, relPath string) {
	sb.WriteString(treeLinePrefix(depth))
	// 输出完整相对路径而不是仅文件名
	if relPath != "" {
		sb.WriteString(relPath + "/" + name)
	} else {
		sb.WriteString(name)
	}
	leaf, ok := val.(*fileLeaf)
	if !ok {
		sb.WriteByte('\n')
		return
	}
	if leaf.Sections > 1 {
		fmt.Fprintf(sb, "  (%d 节)", leaf.Sections)
	}
	if len(leaf.Labels) > 0 {
		sb.WriteString("  [")
		sb.WriteString(strings.Join(leaf.Labels, ", "))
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
