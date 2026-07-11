# 消息窗口加载改造设计

- 确认日期：2026-07-11
- 需求来源：对话页 History 定位失败、误判「已是最早的消息」、重试按钮常亮
- 范围：会话消息列表分页状态、History 定向跳转、操作按钮可见性；Plan 会话复用同一套

## 1. 背景与目标

当前消息列表以「最新 50 条 + load-more」为主，存在三类问题：

1. History 侧栏拉全量 user prompts，但 `scrollToMessage` 只查 DOM，未加载的消息无法定位。
2. `hasMoreFromLatestFetch` 在发消息/合并后用「本地最老 id vs 最新页最老 id」误将 `hasMore` 置为 false，UI 显示「已是最早的消息」但库中仍有更早消息。
3. 重试按钮在 `disabled` 时使用 `disabled:opacity-40`，覆盖 `opacity-0`，agent 运行期间重试按钮常驻半透明；「保存到笔记」不受 loading disable，视觉不一致。

成功标准：

1. 点击 History 中未加载消息 → 能定位并高亮。
2. 发消息后若仍有更早内容，不出现「已是最早的消息」。
3. 新发消息后重试与笔记按钮同为 hover 才出现。

非目标：虚拟列表 / 窗口化渲染（后续可做）。

## 2. 方案选型

采用 **窗口 + 双游标**（不新增 around API）：

| 方案 | 结论 |
|------|------|
| 窗口 + 双游标 + 现有 before/after | **采用** |
| 前端循环 load-more 直到找到目标 | 长会话慢，不采用 |
| 后端 `?around=id` 一次返回 | 与现有分页两套逻辑，本期不做 |

History 跳转策略：**用目标前后各一页替换当前窗口**，之后可继续向上/向下加载。

## 3. 状态模型

将单一 `hasMore` 替换为消息窗口状态：

```ts
type MessageWindow = {
  messages: MessageWithParts[];
  hasMoreOlder: boolean;   // 顶部还可加载更早
  hasMoreNewer: boolean;   // 底部还可加载更新（跳转离开尾部后才可能为 true）
  loadingOlder: boolean;
  loadingNewer: boolean;
  locating: boolean;       // History 定位中
};
```

规则：

| 场景 | 行为 |
|------|------|
| 初始 / 贴最新 | 拉最新一页；`hasMoreOlder = len === PAGE_SIZE`；`hasMoreNewer = false` |
| load older | `before=oldest` prepend；`hasMoreOlder = returned.length === PAGE_SIZE` |
| load newer | `after=newest` append；`hasMoreNewer = returned.length === PAGE_SIZE` |
| 发消息 / SSE（已在尾部，`hasMoreNewer === false`） | 合并新消息；**保持 `hasMoreOlder` 不变**（删除 `oldestLoaded < oldestIncoming → false` 推断） |
| 发消息 / SSE（窗口不在尾部） | 不擅自替换窗口；轮询/提示「有新消息」；「跳到最新」可重置为最新页 |
| History 定位（已在窗口） | 仅 `scrollToMessage` |
| History 定位（不在窗口） | 定向拉取拼窗 → 整窗替换 → 设双 `hasMore*` → `scrollToMessage` |

删除或停用误导性的 `hasMoreFromLatestFetch` 中「已加载比最新页更老 → hasMore=false」分支。

## 4. API 与定位流程

后端沿用现有接口，不新增 around：

- `GET /session/{id}/message` → 最新页
- `GET /session/{id}/message?before=id` → 更早页（不含 cursor）
- `GET /session/{id}/message?after=id` → 更新页（不含 cursor）
- 已有单条 `getMessage(id)` 用于补目标本身

History 定位（目标不在当前窗口）：

1. `getMessages(sessionId, targetId)` → 目标之前最多 `MESSAGE_PAGE_SIZE` 条
2. `getMessage(targetId)` + `getMessagesAfter(sessionId, targetId)` → 目标 + 之后最多一页
3. 合并去重、按 id 升序 → **整窗替换**
4. `hasMoreOlder = olderPage.length === PAGE_SIZE`
5. `hasMoreNewer = newerPage.length === PAGE_SIZE`
6. `scrollToMessage(targetId)`；失败 toast
7. 定位期间 `locating=true`，列表可显示「正在定位…」

Plan 会话（`plan.tsx` / `plan-message-list.tsx`）复用同一套窗口逻辑与 API 客户端封装。

## 5. UI 行为

**列表顶部**

- `hasMoreOlder` → 「加载更早消息」
- `!hasMoreOlder && visibleCount > 5` → 「已是最早的消息」
- `locating` → 「正在定位…」（禁用重复触发）

**列表底部 / 跳到最新**

- `hasMoreNewer` 时显示「加载更新消息」，或复用已有「跳到最新」浮钮
- 「跳到最新」= 重新拉最新页、贴底、重置窗口（`hasMoreNewer=false`）

**重试 / 保存到笔记**

- 共用：默认 `opacity-0`，`group-hover:opacity-100`
- `disabled`：`pointer-events-none`，**不**使用 `disabled:opacity-40`（避免常驻可见）
- agent 忙碌（`loading || hasRunningTools` / plan 的 `planning`）时，重试与笔记均不可点
- 「已保存」成功态可短暂 `opacity-100`（保留现有反馈）

## 6. 主要改动面

| 区域 | 文件（预期） |
|------|----------------|
| 分页工具 | `web/src/lib/message-pagination.ts` |
| 会话状态 | `web/src/context/session.tsx` |
| Plan 状态 | `web/src/context/plan.tsx` |
| 列表 UI | `web/src/components/message-list.tsx`、`plan-message-list.tsx` |
| 按钮 | `web/src/components/message-item.tsx` |
| History | `web/src/components/prompt-history-sidebar.tsx`、`scroll-to-message.ts` |
| API 客户端 | `web/src/api/client.ts`（如需封装 `locateMessageWindow`） |
| 后端 | 原则上不改；若缺单条 GET 再补齐 |

## 7. 测试与验收

- 会话消息 > 50：初始有「加载更早」；发一条新消息后仍可加载更早，不出现误判文案。
- History 点击最新页内消息：直接滚动高亮。
- History 点击未加载旧消息：出现定位态 → 窗口替换 → 滚动高亮；可继续向上/向下加载。
- 跳到最新：回到尾部窗口，`hasMoreNewer=false`。
- 发送消息后 agent 运行中：重试与笔记均 hover 才见，且不可点；空闲后行为一致。
- Plan 会话同等验收。

## 8. 变更记录

- 2026-07-11 初稿：窗口双游标 + History 替换窗 + 按钮可见性统一
