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
		Memory:        lr.memoryOf(ctx),
		DocEmbedOK:    docEmbedOK,
		MemoryEmbedOK: memoryEmbedOK,
		MemoryMDLen:   len(memoryMDContent),
		CallGraphOn:   lr.CallGraphEnabled && lr.callGraphIndexBuilt(ctx, storeDir),
		DocEmbedModel: docEmbedModel,
	}
}

// callGraphIndexBuilt 报告项目目录的调用图/语义索引是否已（手动）构建。
// 只有拿到了可用的索引统计且明确为 0（两个索引家族都没有符号）时才返回
// false；依赖缺失或统计出错都按「无法判定 → 可用」处理，避免临时故障、
// 测试桩把工具误关掉。
func (lr *LoopRunner) callGraphIndexBuilt(ctx context.Context, dir string) bool {
	if dir == "" {
		return false
	}
	determined := false
	if st := lr.callgraphStoreOf(ctx, dir); st != nil {
		if n, _, err := st.Stats(dir); err != nil {
			return true
		} else {
			determined = true
			if n > 0 {
				return true
			}
		}
	}
	if svc := lr.semanticFor(ctx, dir); svc != nil {
		if is := svc.IndexStore(); is != nil {
			if symbols, _, _, err := is.Stats(dir); err != nil {
				return true
			} else {
				determined = true
				if symbols > 0 {
					return true
				}
			}
		}
	}
	return !determined
}

func (lr *LoopRunner) docSearchAvailable(ctx context.Context) bool {
	reg := lr.toolsOf(ctx)
	if reg == nil {
		return false
	}
	return reg.Get("doc_retrieve") != nil
}

func (lr *LoopRunner) memoryEmbedAvailable(ctx context.Context) bool {
	mem := lr.memoryOf(ctx)
	if mem == nil || !mem.Enabled() || mem.Graph == nil {
		return false
	}
	return mem.Graph.Embed != nil
}
