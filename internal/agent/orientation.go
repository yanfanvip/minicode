package agent

import (
	"context"

	"github.com/prasenjeet-symon/minicode/internal/orient"
)

// collectOrientationInput builds orient.Input from loop runner dependencies.
func (lr *LoopRunner) collectOrientationInput(
	ctx context.Context,
	workDir, projectDir, sessionID string,
	memoryMDContent string,
	docEmbedOK bool,
	memoryEmbedOK bool,
	docEmbedModel string,
) orient.Input {
	storeDir := projectDir
	if storeDir == "" {
		storeDir = workDir
	}
	return orient.Input{
		WorkDir:       workDir,
		ProjectDir:    storeDir,
		SessionID:     sessionID,
		DocStore:      lr.docindexStoreOf(ctx, storeDir),
		Callgraph:     lr.callgraphStoreOf(ctx, storeDir),
		NoteStore:     lr.noteStoreOf(ctx),
		Memory:        lr.memoryOf(ctx),
		DocEmbedOK:    docEmbedOK,
		MemoryEmbedOK: memoryEmbedOK,
		MemoryMDLen:   len(memoryMDContent),
		CallGraphOn:   lr.CallGraphEnabled,
		DocEmbedModel: docEmbedModel,
	}
}

func (lr *LoopRunner) docSearchAvailable(ctx context.Context) bool {
	reg := lr.toolsOf(ctx)
	if reg == nil {
		return false
	}
	return reg.Get("doc_retrieve") != nil || reg.Get("doc_search") != nil
}

func (lr *LoopRunner) memoryEmbedAvailable(ctx context.Context) bool {
	mem := lr.memoryOf(ctx)
	if mem == nil || !mem.Enabled() || mem.Graph == nil {
		return false
	}
	return mem.Graph.Embed != nil
}
