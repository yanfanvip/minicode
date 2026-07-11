# SSE + WebSocket 并存与条件轮询设计

- 确认日期：2026-07-11
- 状态：已确认，实现中
- 选型：A — SSE 保留 + 新增 `/api/event/ws`；统一 `lastPushAt`；权威 running；2s 条件轮询；合并不丢窗

## 规则摘要

1. Bus → SSE + WS 双通道；任一推送更新 `lastPushAt`
2. `loop.started` / `loop.done` + `GET /session/{id}/status` 为运行态权威；禁止 `finish=stop` 启发式清 loading
3. Fast poll 2s：仅 running；`now-lastPushAt<2s` skip；ended 停止
4. 贴尾增量 merge；不在尾部只提示「有新消息」，禁止全量替换刷掉当前窗口

详见实现：`internal/server/event_routes.go`、`session_routes.go`、`web/src/context/session.tsx`、`web/src/api/event-ws.ts`
