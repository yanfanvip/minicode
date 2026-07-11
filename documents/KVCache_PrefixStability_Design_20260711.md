# KV Cache 前缀稳定性与 Tool Result 落盘设计

- 确认日期：2026-07-11
- 需求来源：tool result 规则变更后命中率下降排查 + 深度优化
- 状态：已实现（见 `documents/KVCache_PrefixStability_Plan_20260711.md`）
- 相关代码：`internal/agent`、`internal/provider`、`internal/session`、`internal/server/cache_stats_routes.go`、`web/src/pages/cache-monitoring.tsx`

## 1. 背景与目标

方案 C（`7d179b0`）将 `ReadKeepWindow` 从 3 提到 10，并在每次 `convertMessages` 时**临时**改写 tool result。结果是：

1. 未缓存区 `inputTokens` 膨胀 → `cacheRead/input` 比率被稀释；
2. 历史消息内容跨 step 变化 → 前缀累积 cache 失效。

**目标（三维）：**

| 维度 | 目标 |
|------|------|
| 消息稳定性 | 历史消息仅在「首次写入」与「turn 结束/compaction 压缩落盘」时变更 |
| KV Cache | 前缀累积断点；同 turn 多 step 复用 L0 + 已发送历史 |
| Token | turn 结束压缩落盘，控制跨 turn 上下文体积 |

**成功标准：**

- 同 turn 第 2+ step 的 `cacheRead`（API 绝对值）覆盖 L0 + 已稳定历史前缀（provider 支持时）；
- 监控展示 `cacheRead` / `input` / miss 绝对值，且全部来自 API usage；
- turn 结束后超出窗口的读结果已落盘压缩，且 UI 可经 `OriginalOutput` 回看原文。

## 2. 已确认取舍

| 议题 | 选择 |
|------|------|
| Cache 断点策略 | **A. 前缀累积断点**（稳定前缀末尾打 `cache_control`） |
| Tool schema 进 L0 | **A. Schema 文本写入 L0，API 仍传 `tools[]`** |
| 压缩时机 | **A. Turn 结束批量落盘**（同 turn 内不改历史） |
| L1 位置 | **B. L1 挂到本轮 user 消息附言**（历史 messages 紧贴 L0） |
| 原文保留 | **A. 覆盖 `Output`，另存 `OriginalOutput`** |
| 整体路径 | **方案 2：完整前缀缓存** |

## 3. 请求结构与 Cache 断点

### 3.1 逻辑顺序

```
[L0 BaseSystem + 稳定 tool schema 文本]     ← cache_control (ephemeral)
[历史 messages（已冻结，含已落盘压缩结果）]
[本轮 user（正文 + L1 Session Context 附言）]  ← 动态
[本 turn 新增 assistant / tool results…]       ← 动态
—— 断点 2：打在「稳定前缀最后一条 message」——
tools[] 作为 API 顶层字段（排序稳定、紧凑 description，与 L0 摘要一致）
```

### 3.2 规则

1. **L0 一次构建**：`RunLoop` 启动时合并 `buildSystemPrompt` + `orientLite` + **tool schema 文本摘要**，存入 `cachedBaseSystem`，loop 内不变。
2. **L1 不再独立 system**：`SessionSummary` / memory 上下文注入**本轮第一条 user** 附言，格式示例：

   ```
   <user 正文>

   ---
   ## Session Context
   <compaction / memory 摘要>
   ```

3. **双断点**：
   - 断点 1：L0 system（必打）；
   - 断点 2：稳定前缀最后一条 message（存在历史 message 时）；本轮动态段不打断点。
4. **同 turn 多 step**：只追加新消息，禁止改写已发送历史 → 前缀可累积命中。
5. **Provider**：OpenAI 兼容 / Anthropic 按现有字段映射；Ollama / 明确不支持者跳过（避免 400）。

### 3.3 Tool schema 进 L0

- 在 L0 末尾追加固定区块 `## Available Tools`：按名排序的 `name: compactDescription` 列表。
- **本轮范围仅 name+description**，不把完整 JSON Parameter schema 写入 L0（避免 L0 膨胀；真实调用仍靠 `tools[]`）。
- `tools[]` 仍发送，供原生 tool calling；`filterProviderTools` + `sortProviderToolsByName` 保持与 L0 列表一致。
- MCP 工具列表在 loop 启动时固定，禁止 step 内变更顺序/集合。

## 4. Tool Result 优化

### 4.1 生命周期

```
工具执行 → Output=原文落盘（首次发送用原文）
    ↓ 同 turn 多 step
历史只读：convertMessages 不再临时压缩改写
    ↓ turn 结束 或 compaction
按策略压缩 → OriginalOutput←原文（若空），Output←摘要，UpdatePart 落盘
    ↓ 之后请求
直接使用 Output；已压缩则跳过（isAlreadyCompressed）
```

### 4.2 分类策略

| 类型 | 工具 | 行为 |
|------|------|------|
| 定向 | `project_overview`, `doc_search`, `doc_retrieve`, `codebase_map`, `callgraph`, `memory_recall` | 永不压缩 |
| 写 | `edit`, `write`, `submit_plan`, `edit_plan`, `submit_task_breakdown`, `submit_doc_index`, `callgraph_sync`, `clear`（`save_insight` 若属定向则永不压） | turn 结束 → `✅/❌` 状态摘要 |
| 读 | `read`, `grep`, `glob`, `bash`, `web_search`, `dir_tree`, `read_plan`, `ls`, `find` 等 | 保留最近 `ReadKeepWindow` 条全文；更早确定性压缩 |
| 其它（含 MCP） | — | turn 结束按**读工具同一 `ReadKeepWindow`** 计数；滑出窗口则确定性摘要 |

### 4.3 确定性摘要（禁止动态预览）

旧格式含 `N 行` / `首行: xxx`，会导致同输入不同摘要时机产生不同文本。

新格式固定模板，例如：

- 读：`[read: omitted — re-call to refresh]`
- grep：`[grep: omitted — re-call to refresh]`
- bash：`[bash: omitted — re-call to refresh]`
- 写成功：`✅ edit: ok`
- 写失败：`❌ edit: error`（错误信息可截断到固定 maxBytes，截断位置稳定）

`isAlreadyCompressed` 识别前缀：`[较早的`、`[当前 `、`✅`、`❌`、`[` + tool + `: omitted`。

### 4.4 配置（可配置）

`ToolCompressionConfig` 支持默认值 + 环境变量覆盖（实现时优先 env，保持无配置文件时可用）：

| 字段 | 默认建议 | Env 示例 |
|------|----------|----------|
| `ReadKeepWindow` | **5** | `MINICODE_TOOL_READ_KEEP_WINDOW` |
| `MaxUncompressedReadBytes` | 12KiB | `MINICODE_TOOL_MAX_UNCOMPRESSED_BYTES` |
| `TotalToolResultTokenBudget` | 80000 | `MINICODE_TOOL_RESULT_TOKEN_BUDGET` |
| `WriteToolCompress` | true | `MINICODE_TOOL_WRITE_COMPRESS` |
| `WriteToolSummaryMaxBytes` | 200 | — |

Memory/compaction 路径可用更大 window（如 8），但仍在 turn/compaction 时落盘，禁止每 step 临时改写。

### 4.5 数据模型

`session.ToolState` 新增：

```go
OriginalOutput *string `json:"originalOutput,omitempty"`
```

压缩落盘步骤：

1. 若 `OriginalOutput == nil` 且 `Output != nil`，拷贝到 `OriginalOutput`；
2. `Output` 写成摘要；
3. `Store.UpdatePart` 写回。

UI：存在 `OriginalOutput` 时优先展示原文（可附「已压缩发送」标记）；发送路径只用 `Output`。

### 4.6 convertMessages 变更

- **移除**每次调用时的 `compressStaleToolResults` 临时改写（或改为 no-op / 仅识别已压缩）。
- 输出截断 `LimitToolOutputForTool` 仍可在**首次写入 Output 时**应用（执行完成落盘前），之后不再二次截断改写。
- Turn 结束钩子：扫描本 turn（或全会话）tool parts，按配置压缩并落盘。

## 5. 监控（仅 API usage）

### 5.1 数据源

- OpenAI：`usage.prompt_tokens` + `prompt_tokens_details.cached_tokens`
- Anthropic：`input_tokens` + `cache_read_input_tokens` + `cache_creation_input_tokens`
- 写入 `session.TokenCounts`，经现有 cache stats API 聚合

**禁止**用 `EstimateCacheablePrefixTokens` 等本地估算填入监控。

### 5.2 展示指标

| 指标 | 计算 |
|------|------|
| `inputTokens` | API |
| `cacheRead` | API |
| `cacheWrite` | API |
| `cacheMiss` | `max(0, input - cacheRead)`（展示用） |
| `hitRate` | `cacheRead / input`（单请求） |
| 加权命中率 | `ΣcacheRead / Σinput`（汇总，替代「平均的平均」若当前实现有偏） |

UI（`cache-monitoring.tsx`）：强化 Cache Read / Input / Miss 绝对值并排；命中率为辅助。

## 6. 主要改动文件

| 文件 | 变更 |
|------|------|
| `internal/session/message.go` | `OriginalOutput` 字段 |
| `internal/agent/token_opt.go` | 确定性摘要、配置/env、分类清理、落盘压缩 API |
| `internal/agent/loop.go` | L0 含 tool schema；L1 注入本轮 user；turn 结束压缩落盘；convert 不再临时压 |
| `internal/agent/compaction.go` | 压缩前可触发落盘；与 L1 注入路径对齐 |
| `internal/provider/openai.go` / `anthropic.go` | 前缀累积断点；L1 不再作为独立 system（若仍传 SessionSummary 字段则忽略或仅兼容） |
| `internal/provider/provider.go` | `CacheControl` 增加 `BreakpointMessages bool`（默认 true）：是否在稳定前缀末 message 打断点 |
| `internal/server/cache_stats_routes.go` | 加权命中率；绝对值字段已有则强化文档/响应 |
| `web/src/pages/cache-monitoring.tsx` | 绝对值拆分展示 |
| `web` tool 展示组件 | 优先 `originalOutput` |
| `documents/TokenOptimization_20260708.md` | 同步窗口与落盘策略（避免文档过时） |

## 7. 风险与缓解

| 风险 | 缓解 |
|------|------|
| Provider 忽略 message 级 `cache_control` | L0 断点仍生效；监控以 API `cacheRead` 为准验证 |
| L1 挂 user 后模型对摘要注意力变化 | 固定清晰标题 `## Session Context`；memory 模式回归测试 |
| 同 turn 内 token 偏高 | 接受换稳定性；靠执行时 `LimitToolOutputForTool` 控单条体积 |
| 压缩后模型丢细节 | 摘要提示 re-call；定向工具永不压 |
| 双断点超 Anthropic 限制 | 仅 2 个 ephemeral 断点，符合常见限制 |

## 8. 测试计划

1. 单元：确定性摘要、`isAlreadyCompressed`、配置 env、落盘字段拷贝。
2. 单元：`convertMessages` 同输入两次输出字节一致（无临时压缩）。
3. 单元/集成：turn 结束压缩后 DB 中 `Output`/`OriginalOutput`。
4. Provider：请求体含 L0 cache_control + 稳定前缀末 message cache_control；无独立 L1 system。
5. 监控：聚合 `ΣcacheRead/Σinput`；与单条 message Tokens 一致。
6. 回归：memory 模式、compaction、定向工具不压缩。

## 9. 非目标（本轮不做）

- 取消 `tools[]`、纯 prompt tool calling
- 每条 message 都打 cache_control
- 用本地估算替代 API cache 统计
- 同 turn 内滑出窗口立即改写历史

## 10. 变更记录

- 2026-07-11 设计确认（前缀累积 / schema→L0 / turn 末落盘 / L1→user / OriginalOutput）
- 2026-07-11 实现落地：压缩落盘、L0 tool schema、L1 注入 user、双断点、加权命中率监控、UI 原文展示
