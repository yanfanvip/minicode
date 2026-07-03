# 上下文压缩与 KV Cache 改造

- 确认日期：2026-07-03
- 范围：`internal/agent` 压缩规划、`internal/provider` stable/dynamic system

## 设计要点

1. **L0/L1 分离**：`BaseSystem`（稳定，可 cache）与 `SessionSummary`（压缩摘要，动态）分字段传递。
2. **模型感知预算**：`ResolveContextProfile` 按模型 context window 计算 soft/hard limit 与 recent budget。
3. **摘要合并**：`mergeCompactionSummary` append-merge，避免覆盖历史摘要。
4. **Turn 结束摘要**：loop 正常结束时 `SummarizeTurn` 写入 session.compaction_summary。
5. **Provider**：OpenAI/Anthropic 仅对 BaseSystem 打 `cache_control`；SessionSummary 单独 block/message 不 cache。

## 主要文件

- `internal/agent/context_budget.go`
- `internal/agent/compaction.go`
- `internal/agent/loop.go`
- `internal/provider/provider.go`（StreamRequest 字段）
- `internal/provider/openai.go` / `anthropic.go`
