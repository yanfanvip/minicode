# 上下文压缩与 KV Cache 改造

- 确认日期：2026-07-03
- 范围：`internal/agent` 压缩规划、`internal/provider` stable/dynamic system

## 设计要点

1. **L0/L1 分离**：`BaseSystem`（稳定，可 cache）与 `SessionSummary`（压缩摘要，动态）分字段传递。
2. **模型感知预算**：`ResolveContextProfile` 按模型 context window 计算 soft/hard limit 与 recent budget。
3. **摘要合并**：`mergeCompactionSummary` append-merge，避免覆盖历史摘要。
4. **Turn 结束摘要**：loop 正常结束时 `SummarizeTurn` 写入 session.compaction_summary。
5. **Provider**：OpenAI/Anthropic 仅对 BaseSystem 打 `cache_control`；SessionSummary 单独 block/message 不 cache。
6. **Memory 模式**：记忆上下文放入 L1（SessionSummary），user 消息保持纯净以稳定对话前缀；L1 不 cache。
7. **L1 滚动**：`limitSummarySections` 限制摘要段落数；`TurnSummaryBatchTurns` 批量合并轮次摘要。

## 全能力定向层（2026-07-10）

- **OrientationLite**（~800B）：`RunLoop` 启动时一次写入 L0 `BaseSystem` 末尾，汇总 docindex / callgraph / notes / memory / MEMORY.md 状态；同 loop 内稳定可 cache。
- **project_overview** 工具：按需返回完整快照（~4KB），替代多次摸底工具调用。
- **定向类工具**（overview、doc_search、codebase_map、callgraph、memory_recall）同 turn 内不被 `compressStaleToolResults` 压缩。
- 探索顺序见根目录 `AGENT.md`：定向块 → project_overview → callgraph → doc_search → read note → read。

## 第二轮定向瘦身（2026-07-10）

- **L0 整段缓存**：`buildSystemPrompt` + `orientLite` 在 `RunLoop` 启动时合并为 `cachedBaseSystem`，每 step 复用（不再逐步重建）。
- **Prompt 去重/压缩**：AGENT.md 存在时 `projectIndexPrompt` 替换为一行引用；`memoryMDPrompt`/`ResponseLanguagePrompt` 短版；移除重复 `callGraphPrompt` 注入。
- **探索预算**：L0 追加「禁止 glob 摸底、单轮 read ≤5」约束。
- **doc_search → note**：命中结果附带 `.minicode/notes/<id>.md` 路径，减少二次 glob。
- **orient**：`BuildFull` 单次 `Collect`；`BuildLite` 增加 top 文档路径。
- **Breakdown**：新增 `project_overview`/`doc_search`；Plan 启动改 doc_search+note 替代 glob 全目录。
- **L1**：`MaxSessionSummaryChars` 32K → 24K。

## 第三轮全面瘦身（2026-07-10）

- **Agent System 外置**：Build/Plan/Breakdown/Note/Index/Search 精简为一行 + AGENT.md 角色章节；无 AGENT.md 时 `roleWorkflowFallback` 注入短版。
- **MCP 段**：分类长描述改为 `formatMCPToolsCompact` 单行列表。
- **视口/Markdown**：仅 NoteAgent 注入 `markdownCapabilitiesPrompt` + `viewportPrompt`。
- **read 默认**：100 行 → 70 行。
- **orient 模块提示**：解析 `documents/ARCHITECTURE.md` 分层表，写入定向块（≤4 条）。
- **L1**：`MaxSessionSummaryChars` 24K → 20K。

## 压缩有效性修复（2026-07-10）

- **根因**：软限制按「整包请求」触发，但 `splitMessagesByTokenBudget` 仅用 `RecentBudgetTokens`（未扣 L0/L1/工具开销），导致所有消息落在 recent 内 → LLM 失败回退截断也不减条数 → 日志 `308→308`、token 几乎不变。
- **adjustCompactionStrategy**：recent 预算 = softLimit − BaseSystem − SessionSummary − tools。
- **forceSplitOldRecent**：预算内仍超软限时强制丢弃最旧 1/3 消息。
- **compactionWasEffective**：消息数或 token 无实质下降时不记 `DidCompact`、不持久化摘要（避免每 step 空跑 LLM）。
- **soft-limit-truncate**：无效 LLM 压缩后自动激进截断回退。

## 变更记录

- 2026-07-10：全能力定向优化；Memory 模式 L1 分离；P0/P1 KV cache 断点修复。
- 2026-07-10：第二轮 L0 缓存、prompt 瘦身、doc_search 笔记路径、探索预算。
- 2026-07-10：第三轮 Agent 外置、MCP 压缩、read 70 行、ARCHITECTURE 模块提示。

## 主要文件

- `internal/agent/context_budget.go`
- `internal/agent/compaction.go`
- `internal/agent/loop.go`
- `internal/provider/provider.go`（StreamRequest 字段）
- `internal/provider/openai.go` / `anthropic.go`
