# Agent 需求队列

- 日期：2026-07-16
- 设计：`docs/superpowers/specs/2026-07-16-agent-prompt-queue-design.md`

## 行为

- 仅 **Agent（build）** 模式
- 运行中可继续输入；发送后进入持久化队列
- 当前 RunLoop **正常结束**后由后端自动出队执行下一条
- Abort 不清空队列，也不自动继续
- 输入框上方可折叠列表，最多展示 3 条；可删除、点击编辑

## API

- `GET/POST /session/{id}/prompt-queue`
- `PATCH/DELETE /session/{id}/prompt-queue/{itemId}`
- SSE：`prompt_queue.updated`
