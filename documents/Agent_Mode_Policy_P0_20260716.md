# Agent 模式权限 P0（Chat / MCP / ask_user）

- 日期：2026-07-16
- 相关评审：Agent/Plan/Chat 架构评审 P0

## 变更

1. **Chat 只读**：从 `ChatAgent` 移除 `bash`（保留 read/glob/grep 等）；系统提示明确无 bash/write/edit。`agentExcludedTools["chat"]` 含 `bash` 作二次过滤。
2. **MCP 授权**：`Agent.AllowMCP` — `build` / `plan` / `note` / `search` 为 true；`chat` / `breakdown` / `index` / `callgraph` 为 false。未允许的 Agent 不向模型暴露 MCP 工具，执行时 `authorizeToolCall` 拒绝。
3. **ask_user 事件**：`ask_user.waiting` 仅当工具名为 `ask_user` 时发布。

## 测试

`internal/agent/agent_policy_test.go`
