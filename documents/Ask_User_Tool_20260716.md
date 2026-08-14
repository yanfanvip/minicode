# ask_user 用户决策工具

- 日期：2026-07-16

## 行为

Agent（build / plan）在多方案互斥时调用 `ask_user`：

- 最多 5 个选项，单选
- 默认超时 10 分钟，超时采用 `recommended`
- `allow_custom`（默认 true）：UI 末尾可自定义方案
- Abort 会话会取消等待

## API

`POST /session/{id}/ask-user`

```json
{ "callId": "…", "optionId": "a" }
// 或
{ "callId": "…", "customText": "我的方案…" }
```

`callId` 放在 body 中，避免 tool call id 含 `/` 时 path 404。

## 前端

运行中的 `ask_user` tool part 展示选项面板与倒计时。

计划页没有独立的 coding `activeSession`，必须用 `plan.sessionId`（`overrideSessionId`）作为回复目标；不能依赖 `session.activeSession()?.id`，否则面板不会渲染但后端仍在等待。

计划页 SSE 对 `message.part.updated` 应优先应用内联 `part`（含 ask_user metadata），避免防抖拉取晚于 Wait。

## 事件

SSE/Bus：`ask_user.waiting` **仅**在 `ask_user` 工具的 Metadata（进入 waiting）时发布；其它工具的 `message.part.updated` 不会附带该事件。
