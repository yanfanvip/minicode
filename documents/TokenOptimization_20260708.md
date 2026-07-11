# Token 优化落地（20260708）

- 确认日期：2026-07-08
- 范围：Agent loop、压缩、工具输出、Plan/Breakdown 路径

## 1. 已实施项

| 项 | 说明 |
|----|------|
| 日期仅 session 首条 | `shouldInjectSessionDate` + `convertMessages` |
| L1 硬顶 | `MaxSessionSummaryChars` + `capCompactionSummaryText` |
| 同 turn 工具滑动窗口 | turn 结束落盘压缩；默认保留最近 5 条（`MINICODE_TOOL_READ_KEEP_WINDOW` 可配）；同 turn 内不改写历史 |
| Agent 工具裁剪 | `filterProviderTools` 排除无关工具 + 紧凑 description |
| 分级 tool output cap | read/grep/glob 6KB、bash 6KB、codebase_map 8KB |
| grep 条数 | `GrepMaxMatches = 30` |
| 跳过短 turn 摘要 | `shouldSkipTurnSummary` |
| memory 批量写 | 每 3 turn 或退出时 flush |
| 按 Agent output 预算 | `ResolveMaxOutputTokensForAgent` |
| Reasoning 默认 off | 前端 `DEFAULT_REASONING_MODE`；任务空值默认 off |
| Plan 聊天去重 | PlanAgent 系统提示强化 |
| Breakdown 精简 | 规则进 System；长 draft `excerptPlanDraft` |
| viewport 固定 | `fixedSessionViewport` 会话级 |
| Ollama 激进压缩 | `ResolveContextProfile` ollama 分支 |

## 2. KV Cache

- L0 `BaseSystem` 仍单独 cache；L1 `SessionSummary` 不 cache（保持现状）
- 日期不再每 turn 重复注入
- viewport 在 loop 内固定，避免 system 前缀漂移

## 3. 测试

- `internal/agent/token_opt_test.go`
- `internal/agent/breakdown_test.go`（规则位置变更）
- `internal/provider/output_limit_test.go`
