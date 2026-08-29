package tool

import (
	"context"
	"encoding/json"

	"github.com/prasenjeet-symon/minicode/internal/callgraph"
	"github.com/prasenjeet-symon/minicode/internal/docindex"
	"github.com/prasenjeet-symon/minicode/internal/memory"
	"github.com/prasenjeet-symon/minicode/internal/note"
	"github.com/prasenjeet-symon/minicode/internal/orient"
)

// ProjectOverviewOpts wires workspace stores for project_overview.
type ProjectOverviewOpts struct {
	DocStore      *docindex.Store
	Callgraph     *callgraph.Store
	NoteStore     *note.Store
	Memory        func() *memory.Memory
	DocEmbedOK    bool
	CallGraphOn   bool
	DocEmbedModel string
}

// ProjectOverviewTool returns a full project orientation snapshot.
type ProjectOverviewTool struct {
	ProjectOverviewOpts
}

func NewProjectOverviewTool(opts ProjectOverviewOpts) ProjectOverviewTool {
	return ProjectOverviewTool{ProjectOverviewOpts: opts}
}

func (ProjectOverviewTool) ID() string { return "project_overview" }

func (ProjectOverviewTool) Description() string {
	return `返回项目全能力定向快照：文档索引状态、调用图规模、笔记路径、Agentic Memory 与 embedding 可用性。
	在 L0「项目定向」信息不足时调用一次，可替代 doc_index_map + callgraph stats + glob notes 组合摸底。
参数 include_notes（默认 true）控制是否列出笔记路径。`
}

func (ProjectOverviewTool) Parameters() json.RawMessage {
	return json.RawMessage(`{
		"type": "object",
		"properties": {
			"include_notes": {
				"type": "boolean",
				"description": "是否包含笔记路径列表（默认 true）"
			}
		}
	}`)
}

func (t ProjectOverviewTool) Execute(ctx context.Context, args json.RawMessage, tctx Context) (Result, error) {
	var params struct {
		IncludeNotes *bool `json:"include_notes"`
	}
	_ = json.Unmarshal(args, &params)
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

	out = LimitToolOutputForTool("project_overview", out)
	return Result{
		Title:  "项目概览",
		Output: out,
	}, nil
}
