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

采用 **窗口 + 双游标**，并 **加固后端分页契约**（`hasMore*` 由查询侧权威给出）：

| 方案 | 结论 |
|------|------|
| 窗口 + 双游标 + before/after/around | **采用** |
| 前端仅用 `len === PAGE_SIZE` 猜 hasMore | **不采用**（恰好满页会误判；与并发插入不同步） |
| 前端循环 load-more 直到找到目标 | 长会话慢，不采用 |
| History 两次请求客户端拼窗 | **改为** 单次 `around` 服务端拼窗（同一读路径，避免竞态空洞） |

History 跳转策略：**服务端按目标 id 返回窗口 + `hasMoreOlder`/`hasMoreNewer`**，前端整窗替换后可继续双向加载。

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
| 初始 / 贴最新 | 拉最新页响应；采用响应内 `hasMoreOlder`；`hasMoreNewer = false` |
| load older | `before=oldest` prepend；采用响应内 `hasMoreOlder` |
| load newer | `after=newest` append；采用响应内 `hasMoreNewer` |
| 发消息 / SSE（已在尾部，`hasMoreNewer === false`） | 合并新消息；**保持 `hasMoreOlder` 不变**（禁止用本地最老 id 与最新页比较来清零） |
| 发消息 / SSE（窗口不在尾部） | 不擅自替换窗口；若 `after=newest` 轮询到新消息则 `hasMoreNewer=true` 或提示「有新消息」；「跳到最新」重置窗口 |
| History 定位（已在窗口） | 仅 `scrollToMessage` |
| History 定位（不在窗口） | `around=target` → 整窗替换 → 采用响应双 `hasMore*` → `scrollToMessage` |

删除误导性的 `hasMoreFromLatestFetch`（尤其是 `oldestLoaded < oldestIncoming → false`）。

**前端不得再靠 `messages.length === PAGE_SIZE` 推断边界**；`hasMoreOlder` / `hasMoreNewer` 只信任 API 返回值（或 around 返回值）。

## 4. API、SQL 稳定性与定位流程

### 4.1 游标与排序不变量（强制）

1. **唯一游标字段**：消息主键 `id`（`msg_` + ULID）。字典序与时间单调一致；**禁止**用 `time_created` 做分页游标。
2. **所有列表 SQL** 统一 `ORDER BY id ASC` 或内层 `ORDER BY id DESC LIMIT` 再外层 `ORDER BY id ASC`；返回给前端的数组 **永远升序**。
3. **半开区间**：
   - older：`id < before`（不含 cursor）
   - newer：`id > after`（不含 cursor）
   - around：`older ∪ {target} ∪ newer`，target 必须存在且 `session_id` 匹配，否则 404。
4. **索引**：现有 `idx_message_session(session_id, time_created)` **不能**稳定支撑 `WHERE session_id=? AND id<? ORDER BY id`。新增：

   ```sql
   CREATE INDEX IF NOT EXISTS idx_message_session_id ON message(session_id, id);
   ```

### 4.2 现有 SQL 评估

| 方法 | 当前 SQL | 结论 |
|------|----------|------|
| 最新页 | `DESC LIMIT n` 子查询再 `ASC` | 方向正确，保留 |
| before 页 | `id < ? DESC LIMIT n` 再 `ASC` | 方向正确，保留 |
| after 页 | `id > ? ASC LIMIT n` | 方向正确，保留 |
| hasMore | 前端 `len === PAGE_SIZE` | **不稳定**：剩余恰好 n 条时假阳性；并发插入时与窗口脱节 |
| History 拼窗 | 客户端 before + getMessage + after | **不稳定**：两次查询间可能插入新消息，窗口与 hasMore 短暂不一致 |

### 4.3 hasMore 权威计算（limit+1）

Store 层对每个方向 **多取 1 条**，只返回 `limit` 条，并用多出的那条定界：

```text
fetchLimit = limit + 1
rows = query(... LIMIT fetchLimit)
hasMore = len(rows) > limit
items = rows[:limit]   // 保持 ASC
```

- 最新页 / before 页 → 只产出 `hasMoreOlder`（最新窗同时 `hasMoreNewer=false`）
- after 页 → 只产出 `hasMoreNewer`
- around 页 → 对 older、newer 各自 limit+1，同时产出两个 flag

可选加固（around 或调试用）：`EXISTS (SELECT 1 FROM message WHERE session_id=? AND id < ? LIMIT 1)`，与 limit+1 等价，优先统一用 limit+1，避免两套语义。

### 4.4 响应契约

列表接口改为带元数据的对象（前端同步改 client）：

```json
{
  "items": [ /* MessageWithParts, ASC */ ],
  "hasMoreOlder": true,
  "hasMoreNewer": false
}
```

查询参数：

| 请求 | 语义 |
|------|------|
| `GET .../message` | 最新 `limit` 条；`hasMoreNewer=false`；`hasMoreOlder` 由 limit+1 |
| `GET .../message?before=id` | 严格更早一页；更新 `hasMoreOlder`；`hasMoreNewer` 可由客户端保持或服务端不置 |
| `GET .../message?after=id` | 严格更新一页；更新 `hasMoreNewer` |
| `GET .../message?around=id` | 目标前后各最多 `limit` 条（含目标）；一次读路径返回双 flag |

互斥：`before` / `after` / `around` 同时出现时返回 400。

`around` Store 伪代码（同一连接/只读事务内执行，避免拼窗竞态）：

```text
target = GetMessage(around)  // 校验 session_id
if target == nil → 404
older = GetBefore(around, limit+1) → trim + hasMoreOlder
newer = GetAfter(around, limit+1)  → trim + hasMoreNewer
items = older + [target] + newer   // ASC，已保证无重叠
```

### 4.5 并发插入与窗口一致性

| 场景 | 保证 |
|------|------|
| 停在尾部发新消息 | 轮询/SSE `after=newest` 追加；不改 `hasMoreOlder` |
| 停在中间时尾部新增 | 不自动并入窗口；`hasMoreNewer` 在下次 after 探测到数据后为 true，或「有新消息」提示 |
| 定位 around 过程中新增 | 单次 around 查询内 older/target/newer 一致；定位完成后若尾部又新增，走「不在尾部」规则 |
| load older 时尾部新增 | prepend 只影响顶部；底部 newest 游标不变，不出现空洞 |
| 删除消息（若未来支持） | 本期不建模；游标仍以 id 为准，缺页时靠 hasMore+空页收敛 |

### 4.6 前端定位流程

1. 目标已在窗口 → `scrollToMessage`
2. 否则 `GET .../message?around=targetId` → 整窗替换 → 写入双 `hasMore*` → `scrollToMessage`；失败 toast
3. `locating=true` 期间显示「正在定位…」

Plan 会话复用同一 Store/API 契约与窗口状态机。

## 5. UI 行为

**列表顶部**

- `hasMoreOlder` → 「加载更早消息」
- `!hasMoreOlder && visibleCount > 5` → 「已是最早的消息」
- `locating` → 「正在定位…」（禁用重复触发）

**列表底部 / 跳到最新**

- `hasMoreNewer` 时显示「加载更新消息」，或复用已有「跳到最新」浮钮
- 「跳到最新」= 重新拉最新页、贴底、重置窗口（`hasMoreNewer=false`）
- 初始进入会话 / Plan 时默认展示最新页并贴底，不再恢复旧的顶部 scrollTop；History 定位和 load-more 仍由各自 pin/补偿逻辑保持位置。

**重试 / 保存到笔记**

- 共用：默认 `opacity-0`，`group-hover:opacity-100`
- `disabled`：`pointer-events-none`，**不**使用 `disabled:opacity-40`（避免常驻可见）
- agent 忙碌（`loading || hasRunningTools` / plan 的 `planning`）时，重试与笔记均不可点
- 「已保存」成功态可短暂 `opacity-100`（保留现有反馈）

## 6. 主要改动面

| 区域 | 文件（预期） |
|------|----------------|
| DB 迁移 | `internal/db/` 新增 `idx_message_session_id(session_id, id)` |
| Store | `internal/session/store.go`：limit+1、around、分页结果类型；补 Store 单测 |
| HTTP | `session_routes.go` / `plan_routes.go`：响应 envelope；`around`；参数互斥 |
| 分页工具 | `web/src/lib/message-pagination.ts` |
| 会话 / Plan 状态 | `session.tsx`、`plan.tsx` |
| 列表 UI | `message-list.tsx`、`plan-message-list.tsx` |
| 按钮 | `message-item.tsx` |
| History | `prompt-history-sidebar.tsx`、`scroll-to-message.ts` |
| API 客户端 | `client.ts`：解析 `{ items, hasMoreOlder, hasMoreNewer }` |

## 7. 测试与验收

**功能**

- 会话消息 > 50：初始有「加载更早」；发一条新消息后仍可加载更早，不出现误判文案。
- History 点击最新页内消息：直接滚动高亮。
- History 点击未加载旧消息：定位态 → around 换窗 → 高亮；可双向加载。
- 跳到最新：尾部窗口，`hasMoreNewer=false`。
- 按钮：agent 运行中重试/笔记均 hover 才见且不可点。

**SQL / hasMore 正确性（Store 单测必覆盖）**

- 总数恰好 `PAGE_SIZE`：最新页 `hasMoreOlder=false`（limit+1 不得误判为 true）。
- 总数 `PAGE_SIZE+1`：最新页 `hasMoreOlder=true`，再 before 一次后为 false，且无重复/空洞。
- before/after 往返：从中间窗 load older 再 load newer，id 序列连续、与全表切片一致。
- around 目标为最早/最中/最新：双 flag 与全表边界一致；items 含目标且 ASC。
- 插入比当前 newest 更大的 id 后：未在尾部时 after 探测使 `hasMoreNewer=true`；在尾部时追加不改 `hasMoreOlder`。

## 8. 变更记录

- 2026-07-11 初稿：窗口双游标 + History 替换窗 + 按钮可见性统一
- 2026-07-11 修订：后端 limit+1 / around 权威 hasMore；`(session_id,id)` 索引；禁止前端长度猜边界
- 2026-07-11 关联：实时推送见 `Realtime_Push_Poll_Design_20260711.md`（SSE+WS、2s 条件轮询、权威 running）
- 2026-07-11 修订：会话 / Plan 首屏改为最新页贴底；发送与推送继续走 `after=newest` 增量合并，不因历史滚动缓存回到头部。
