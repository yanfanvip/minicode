package tool

import (
	"context"
	"encoding/json"
	"log/slog"

	"github.com/prasenjeet-symon/minicode/internal/memory"
	"github.com/prasenjeet-symon/minicode/internal/provider"
)

// MemoryRecallTool lets the LLM query the agentic knowledge graph on demand.
// Synthesis uses the session's currently selected model: the tool resolves the
// provider from the model ID via the registry and builds a per-call chat client.
type MemoryRecallTool struct {
	Memory   *memory.Memory
	Registry *provider.Registry
}

func NewMemoryRecallTool(mem *memory.Memory, registry *provider.Registry) MemoryRecallTool {
	return MemoryRecallTool{Memory: mem, Registry: registry}
}

func (t MemoryRecallTool) ID() string        { return "memory_recall" }
func (t MemoryRecallTool) Description() string { return "在 agentic 记忆图谱中搜索与特定问题相关的历史事实、上下文和先前推理。当你需要精确的历史细节（如确切的配置值、文件路径、先前做出的决策）时使用此工具，这些内容在 <prior_context> 中可能被过于粗略地摘要。" }

func (t MemoryRecallTool) Parameters() json.RawMessage {
	return json.RawMessage(`{
		"type": "object",
		"required": ["question"],
		"properties": {
			"question": {
				"type": "string",
				"description": "在记忆图谱中查找的清晰、具体的问题。"
			}
		}
	}`)
}

func (t MemoryRecallTool) Execute(ctx context.Context, args json.RawMessage, tctx Context) (Result, error) {
	if t.Memory == nil || !t.Memory.Enabled() {
		return Result{Title: "记忆回溯", Output: "Agentic 记忆未启用。"}, nil
	}

	var params struct {
		Question string `json:"question"`
	}
	if err := json.Unmarshal(args, &params); err != nil {
		return Result{}, err
	}
	if params.Question == "" {
		return Result{Title: "记忆回溯", Output: "未提供问题。"}, nil
	}

	slog.Info("memory_recall tool invoked", "question", params.Question, "session", tctx.SessionID)

	// Build a synthesis client from the session's selected model so recall
	// uses the same LLM the user is chatting with. Falls back to nil (raw
	// tree, no synthesis) when the model can't be resolved.
	var chat memory.ChatClient
	if t.Registry != nil && tctx.Model != "" {
		if p := t.Registry.ResolveProvider(tctx.Model); p != nil {
			chat = memory.NewChatClient(p, tctx.Model)
		}
	}

	recall := t.Memory.RecallMemory(ctx, string(tctx.SessionID), params.Question, chat)
	if recall == "" {
		return Result{Title: "记忆回溯", Output: "在记忆中未找到相关的历史上下文。"}, nil
	}

	// 应用输出限制，避免返回过大的结果
	output := LimitToolOutput(recall)
	return Result{Title: "记忆回溯", Output: output}, nil
}
