package orient

import (
	"fmt"
	"strings"

	"github.com/prasenjeet-symon/minicode/internal/callgraph"
	"github.com/prasenjeet-symon/minicode/internal/docindex"
	"github.com/prasenjeet-symon/minicode/internal/memory"
)

const (
	// MaxLiteBytes caps L0 orientation block size for KV cache stability.
	MaxLiteBytes = 800
	// MaxFullBytes caps project_context overview output before outer tool limit.
	MaxFullBytes = 4096
)

// Input aggregates workspace stores for orientation snapshots.
type Input struct {
	WorkDir       string // checkout path (may be a task worktree)
	ProjectDir    string // persisted stores key (repo root); defaults to WorkDir
	SessionID     string
	DocStore      *docindex.Store
	Callgraph     *callgraph.Store
	Memory        *memory.Memory
	DocEmbedOK    bool
	MemoryEmbedOK bool
	MemoryMDLen   int
	CallGraphOn   bool
	DocEmbedModel string
}

// Snapshot holds collected orientation metrics.
type Snapshot struct {
	DocFiles      int
	DocSections   int
	DocEmbedOK    bool
	CGNodes       int
	CGEdges       int
	MemoryOn      bool
	MemoryFacts   int
	MemoryEmbedOK bool
	TopDocTitles  []docEntry
}

type docEntry struct {
	Path    string
	Labels  string
	Summary string
}

// storeDir returns the workspace key for DB-backed stores (doc index).
func storeDir(in Input) string {
	if in.ProjectDir != "" {
		return in.ProjectDir
	}
	return in.WorkDir
}

// Collect gathers orientation metrics from workspace stores.
func Collect(in Input) Snapshot {
	var snap Snapshot
	snap.DocEmbedOK = in.DocEmbedOK
	snap.MemoryEmbedOK = in.MemoryEmbedOK
	persistDir := storeDir(in)

	if in.DocStore != nil && persistDir != "" {
		docs, err := in.DocStore.ListDocsEnriched("")
		if err == nil {
			snap.DocFiles = len(docs)
			for _, d := range docs {
				snap.DocSections += d.SectionCount
				if !d.HasEmbedding {
					snap.DocEmbedOK = false
				}
			}
			snap.TopDocTitles = topDocs(docs, 5)
		}
	}

	if in.Callgraph != nil && in.WorkDir != "" && in.CallGraphOn {
		n, e, err := in.Callgraph.Stats(in.WorkDir)
		if err == nil {
			snap.CGNodes = n
			snap.CGEdges = e
		}
	}

	if in.Memory != nil && in.Memory.Enabled() {
		snap.MemoryOn = true
		if in.SessionID != "" && in.Memory.Store != nil {
			_, _, facts, err := in.Memory.Store.Stats(in.SessionID)
			if err == nil {
				snap.MemoryFacts = facts
			}
		}
	}

	return snap
}

func topDocs(docs []*docindex.DocSummary, n int) []docEntry {
	if n <= 0 {
		return nil
	}
	prefer := make([]*docindex.DocSummary, 0, len(docs))
	rest := make([]*docindex.DocSummary, 0, len(docs))
	for _, d := range docs {
		if strings.HasPrefix(d.DocPath, "documents/") {
			prefer = append(prefer, d)
		} else {
			rest = append(rest, d)
		}
	}
	ordered := append(prefer, rest...)
	out := make([]docEntry, 0, n)
	for _, d := range ordered {
		if len(out) >= n {
			break
		}
		labels := strings.Join(d.Labels, ", ")
		if len(labels) > 40 {
			labels = labels[:40] + "..."
		}
		sum := d.Summary
		if len(sum) > 60 {
			sum = sum[:60] + "..."
		}
		out = append(out, docEntry{Path: d.DocPath, Labels: labels, Summary: sum})
	}
	return out
}

func formatLite(snap Snapshot, in Input) string {
	var b strings.Builder
	b.WriteString("## 项目定向\n\n")
	fmt.Fprintf(&b, "- 文档索引: %d 文件 / %d 节 / embedding: %s\n",
		snap.DocFiles, snap.DocSections, yesNo(snap.DocEmbedOK && in.DocEmbedOK))
	if in.CallGraphOn {
		fmt.Fprintf(&b, "- 调用图: %d 节点 / %d 边\n", snap.CGNodes, snap.CGEdges)
	} else {
		b.WriteString("- 调用图: 未启用\n")
	}
	if snap.MemoryOn {
		fmt.Fprintf(&b, "- Agentic Memory: 开 / %d facts / embed: %s\n",
			snap.MemoryFacts, yesNo(snap.MemoryEmbedOK))
	} else {
		b.WriteString("- Agentic Memory: 关\n")
	}
	if in.MemoryMDLen > 0 {
		fmt.Fprintf(&b, "- MEMORY.md: %dB 已注入 L0\n", in.MemoryMDLen)
	} else {
		b.WriteString("- MEMORY.md: 无\n")
	}
	b.WriteString("- 下一步: ")
	b.WriteString(nextStepHint(snap, in))
	if len(snap.TopDocTitles) > 0 {
		b.WriteString("\n- 文档: ")
		for i, d := range snap.TopDocTitles {
			if i >= 2 {
				break
			}
			if i > 0 {
				b.WriteString("; ")
			}
			path := d.Path
			if len(path) > 32 {
				path = path[:32] + "..."
			}
			b.WriteString(path)
		}
	}
	if hints := architectureModuleHints(in.WorkDir, 4); len(hints) > 0 {
		b.WriteString("\n- 模块: ")
		b.WriteString(strings.Join(hints, "; "))
	}
	return b.String()
}

// BuildLite returns a compact L0 orientation block (<= MaxLiteBytes).
func BuildLite(in Input) string {
	snap := Collect(in)
	out := formatLite(snap, in)
	if len(out) > MaxLiteBytes {
		out = strings.TrimRight(out[:MaxLiteBytes], " \t\n\r") + "\n...(定向块已截断)"
	}
	return out
}

// BuildFull returns a detailed snapshot for project_context overview (<= MaxFullBytes).
func BuildFull(in Input) string {
	snap := Collect(in)
	var b strings.Builder
	b.WriteString("# 项目概览\n\n")
	b.WriteString(formatLite(snap, in))
	b.WriteString("\n\n### 文档入口 (top)\n")
	if len(snap.TopDocTitles) == 0 {
		b.WriteString("(无已索引文档 — 请在 Web UI 构建文档索引)\n")
	} else {
		for _, d := range snap.TopDocTitles {
			fmt.Fprintf(&b, "- %s", d.Path)
			if d.Labels != "" {
				fmt.Fprintf(&b, " [%s]", d.Labels)
			}
			if d.Summary != "" {
				fmt.Fprintf(&b, " — %s", d.Summary)
			}
			b.WriteString("\n")
		}
	}
	b.WriteString("\n### 探索顺序\n")
	b.WriteString("定向块 → callgraph+doc_retrieve(并行) → read 源码验证 → grep\n")
	if in.DocEmbedModel != "" {
		fmt.Fprintf(&b, "\n文档 embedding 模型: %s\n", in.DocEmbedModel)
	}
	if hint := SubdirLine(in.WorkDir); hint != "" {
		b.WriteString("\n### 目录结构\n")
		b.WriteString(hint)
		b.WriteString("\n")
	}
	b.WriteString("\n说明: project_context doc_tree 仅含已索引文档，不含 .go 源码。\n")
	out := b.String()
	if len(out) > MaxFullBytes {
		out = strings.TrimRight(out[:MaxFullBytes], " \t\n\r") + "\n...(概览已截断)"
	}
	return out
}

func yesNo(ok bool) string {
	if ok {
		return "yes"
	}
	return "no"
}

func nextStepHint(snap Snapshot, in Input) string {
	if snap.DocFiles == 0 && snap.CGNodes == 0 {
		return "索引未构建且不会自动构建 → 可先用 grep/read；需要时手动构建"
	}
	if snap.DocFiles == 0 {
		return "无文档索引 → callgraph search 定位源码（索引需手动构建）"
	}
	if snap.CGNodes == 0 {
		// 调用图未构建时 callgraph 工具不启用，不能引导模型去调它。
		if in.CallGraphOn {
			return "调用图为空且不会自动构建 → 先用 doc_retrieve/read 源码"
		}
		return "调用图未启用（未构建或已关闭）→ doc_retrieve/read/grep 源码"
	}
	return "信息不足时 project_context；架构 doc_retrieve；符号 callgraph search"
}
