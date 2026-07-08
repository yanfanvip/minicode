# Agent & Plan 优化归档（2026-07-08）

## 背景与目标

在代码审查基础上，收敛 Agent/Plan 执行路径：仅通过 Web UI 操作，修复确定性 Bug，统一 LLM Prompt 为中文，并在不改动主对话上下文管线的前提下保证 KV Cache 友好。

## 变更摘要

### CLI 收敛

- 删除 `minicode run`、`minicode plan`、`minicode index`
- 保留 `minicode serve`（及默认 `minicode`）作为唯一入口
- 文档索引、Plan、Task 均通过 Web API 触发

### P0 Bug 修复

| 问题 | 修复 |
|------|------|
| 任务 Prompt `---\n` 字面量 | `buildTaskPrompt` 使用正确换行 |
| Claim 后消息创建失败 | 消息在 Claim 前创建；失败时 `rollbackTaskStart` |
| Plan Prompt 竞态 | `handlePlanPrompt` 先 `cancelPlanLoop` |

### Prompt 中文化

- `finalPlanPrompt`（锁定润色）
- `BreakdownPrompt`（任务分解）
- `buildSystemPrompt` memory 附录
- `SummarizeTurn` 摘要标题
- Indexer 用户消息

保留：工具名（`submit_plan`、`submit_task_breakdown`）、文件路径、Git/PR 术语。

### Breakdown 校验

- `validateTaskDefs`：依赖 ≤1、索引合法、无环
- `validateParallelFileOwnership`：并行任务 description 文件路径冲突检测

### ReasoningMode

- `plan.reasoning_mode` 列（迁移 `036_plan_reasoning_mode.sql`）
- Plan prompt / retry 时持久化；锁定润色、Breakdown、自动启动任务继承

### Agent 执行（不改上下文结构）

- 同轮 `bash`/`write`/`edit` 串行，只读工具并行
- Thinking 溢出重试仅降级 `ReasoningMode`，不修改 `BaseSystem` / messages

## KV Cache 边界

**未改动**：

- `convertMessages` / `PlanContext` 压缩逻辑
- `GetMessages` 1000 上限
- 每轮日期注入策略

任务相关修复均在 `internal/server/`，任务初始 user message 为一次性注入，不影响 L0 `BaseSystem` 稳定性。

## 测试

- `internal/server/breakdown_validate_test.go`
- `internal/agent/breakdown_test.go`
- `internal/agent/loop_helpers_test.go`

## 变更记录

- 2026-07-08 实施 Agent & Plan 优化计划 @AI
