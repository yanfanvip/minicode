package tool

import (
	"context"
	"encoding/json"
	"log/slog"
	"time"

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

func (t MemoryRecallTool) ID() string          { return "memory_recall" }
func (t MemoryRecallTool) Description() string { return "检索历史记忆" }

func (t MemoryRecallTool) Parameters() json.RawMessage {
	return json.RawMessage(`{
		"type": "object",
		"required": ["query"],
		"properties": {
			"query": {
				"type": "string",
				"description": "在记忆图谱中查找的清晰、具体的问题。"
			}
		}
	}`)
}

const memoryRecallTimeout = 8 * time.Second

func (t MemoryRecallTool) Execute(ctx context.Context, args json.RawMessage, tctx Context) (Result, error) {
	if t.Memory == nil || !t.Memory.Enabled() {
		return Result{Title: "记忆回溯", Output: "Agentic 记忆未启用。"}, nil
	}

	var params struct {
		Query    string `json:"query"`
		Question string `json:"question"` // 兼容旧参数名
	}
	if err := json.Unmarshal(args, &params); err != nil {
		return Result{}, err
	}
	question := params.Query
	if question == "" {
		question = params.Question
	}
	if question == "" {
		return Result{Title: "记忆回溯", Output: "未提供问题。"}, nil
	}

	slog.Info("memory_recall tool invoked", "query", question, "session", tctx.SessionID)

	// Build a synthesis client from the session's selected model so recall
	// uses the same LLM the user is chatting with. Falls back to nil (raw
	// tree, no synthesis) when the model can't be resolved.
	var chat memory.ChatClient
	if t.Registry != nil && tctx.Model != "" {
		if p := t.Registry.ResolveProvider(tctx.Model); p != nil {
			chat = memory.NewChatClient(p, tctx.Model)
		}
	}

	recallCtx, cancelRecall := context.WithTimeout(ctx, memoryRecallTimeout)
	defer cancelRecall()
	recall := t.Memory.RecallMemory(recallCtx, string(tctx.SessionID), question, chat)
	if recall == "" {
		return Result{Title: "记忆回溯", Output: "在记忆中未找到相关的历史上下文。"}, nil
	}

	// 应用输出限制，避免返回过大的结果
	output := LimitToolOutput(recall)
	return Result{Title: "记忆回溯", Output: output}, nil
}
