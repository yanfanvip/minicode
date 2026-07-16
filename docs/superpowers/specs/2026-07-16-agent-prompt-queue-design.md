# Agent 需求队列设计

- 日期：2026-07-16
- 状态：已实现

## 1. 目标

Agent 模式（`build`）下，当前任务运行中仍可输入新需求；需求进入持久化队列。当前 RunLoop **正常结束**后由后端自动出队并执行下一条。UI 参考 Cursor：输入框上方可折叠列表，最多展示 3 条。

## 2. 决策

| 项 | 选择 |
|----|------|
| 出队时机 | 仅正常 `loop.done`（方案 2：后端 drain） |
| 范围 | 仅 Agent（`build`） |
| 队列操作 | 展示、删除、点击编辑 |
| 持久化 | 后端 SQLite |
| Abort | 不 drain；队列保留 |

## 3. 数据模型

表 `session_prompt_queue`：

- `id` TEXT PK
- `session_id` TEXT NOT NULL
- `content` TEXT NOT NULL
- `agent` TEXT NOT NULL DEFAULT 'build'
- `model` TEXT NOT NULL DEFAULT ''
- `reasoning_mode` TEXT NOT NULL DEFAULT ''
- `position` INTEGER NOT NULL
- `time_created` INTEGER NOT NULL

索引：`(session_id, position)`。

## 4. API

- `GET /session/{id}/prompt-queue`
- `POST /session/{id}/prompt-queue` — body: `{ content, agent?, model?, reasoningMode?, viewportWidth?, viewportHeight? }`
  - idle：出队逻辑/直接执行（写 user msg + startSessionLoop），不积压
  - running：入队
- `PATCH /session/{id}/prompt-queue/{itemId}` — `{ content }`
- `DELETE /session/{id}/prompt-queue/{itemId}`
- SSE：`prompt_queue.updated` `{ sessionId }`

## 5. 后端调度

- `startSessionLoop` 的 goroutine 在 **成功路径**（`RunLoop` err==nil）且 token 仍有效时调用 `drainPromptQueue`
- Abort / cancel / RunLoop error：**不** drain
- Chat 与显式 `/prompt` 保持可 cancel 旧 loop；Agent 运行中前端走 queue API
- drain：FIFO 取队首 → 删除行 → 写 user message → `startSessionLoop`

## 6. 前端

- `PromptInput` 上方队列组件；仅 Agent + 非空
- 折叠；展开最多 3 条；+N
- 运行中可输入；发送 → POST queue
- 点击编辑 → PATCH；删除 → DELETE
- SSE / 切会话时刷新

## 7. 非目标

拖拽排序、插队打断、Chat/Plan 队列、Abort 后自动继续。
