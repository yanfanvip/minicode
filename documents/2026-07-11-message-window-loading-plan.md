# Message Window Loading Implementation Plan

> **For agentic workers:** REQUIRED SUB-SKILL: Use superpowers:subagent-driven-development (recommended) or superpowers:executing-plans to implement this plan task-by-task. Steps use checkbox (`- [ ]`) syntax for tracking.

**Goal:** 用权威 `hasMoreOlder`/`hasMoreNewer` + `around` 换窗修复 History 定位、误判最早消息、重试按钮常亮。

**Architecture:** Store 层用 `id` 半开游标 + limit+1 产出分页元数据；HTTP 返回 `{items,hasMoreOlder,hasMoreNewer}`；前端维护双向窗口状态机；History 调 `around` 整窗替换后滚动。

**Tech Stack:** Go/SQLite（goose）、SolidJS/TypeScript、现有 `session` Store 与 `web/src` 会话上下文。

**Spec:** `documents/2026-07-11-message-window-loading-design.md`

---

## File map

| File | Responsibility |
|------|----------------|
| `internal/db/040_message_session_id_index.sql` | `(session_id, id)` 索引 |
| `internal/session/message_page.go` | `MessagePage` 类型 |
| `internal/session/store.go` | `GetMessagePage` / `GetMessagesAround`（limit+1）；保留原 `GetMessages*` 给 agent |
| `internal/session/message_page_test.go` | Store 分页/around/边界单测 |
| `internal/server/session_routes.go` | 列表 envelope + `around` + 参数互斥 |
| `internal/server/plan_routes.go` | Plan 消息列表同样契约 |
| `web/src/api/client.ts` | `MessagePage` 类型与 getMessages* / getMessagesAround |
| `web/src/lib/message-pagination.ts` | 去掉错误推断；窗口辅助函数 |
| `web/src/context/session.tsx` | 双 hasMore + locate + load newer |
| `web/src/context/plan.tsx` | 同上 |
| `web/src/components/message-list.tsx` | 顶部/底部 UI、定位态 |
| `web/src/components/plan-message-list.tsx` | 同上 |
| `web/src/components/prompt-history-sidebar.tsx` | 调用 locate |
| `web/src/lib/scroll-to-message.ts` | 可保留；定位由 context 编排 |
| `web/src/components/message-item.tsx` | 按钮可见性一致 |

---

### Task 1: DB index migration

**Files:**
- Create: `internal/db/040_message_session_id_index.sql`

- [ ] **Step 1: Add migration**

```sql
-- +goose Up
CREATE INDEX IF NOT EXISTS idx_message_session_id ON message(session_id, id);

-- +goose Down
DROP INDEX IF EXISTS idx_message_session_id;
```

- [ ] **Step 2: Commit**

```bash
git add internal/db/040_message_session_id_index.sql
git commit -m "chore(db): index message(session_id, id) for cursor pagination"
```

---

### Task 2: MessagePage type + Store pagination (TDD)

**Files:**
- Create: `internal/session/message_page.go`
- Create: `internal/session/message_page_test.go`
- Modify: `internal/session/store.go`（新增方法；**不要改**现有 `GetMessages`/`GetMessagesAfter` 签名，agent 仍用它们）

- [ ] **Step 1: Write failing tests**

Create `internal/session/message_page_test.go`:

```go
package session

import (
	"path/filepath"
	"testing"
	"time"

	"github.com/prasenjeet-symon/minicode/internal/db"
	"github.com/prasenjeet-symon/minicode/internal/id"
)

func setupStore(t *testing.T) *Store {
	t.Helper()
	database, err := db.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = database.Close() })
	return NewStore(database)
}

func seedSession(t *testing.T, s *Store, n int) (SessionID, []MessageID) {
	t.Helper()
	sid := SessionID(id.NewSessionID())
	now := time.Now().UnixMilli()
	if err := s.Create(&Session{
		ID: sid, ProjectID: "p", Directory: t.TempDir(), Title: "t",
		CreatedAt: now, UpdatedAt: now,
	}); err != nil {
		t.Fatal(err)
	}
	ids := make([]MessageID, 0, n)
	for i := 0; i < n; i++ {
		mid := MessageID(id.NewMessageID())
		// Ensure strict id order even if ULID collides in same ms: sleep not needed;
		// NewMessageID is monotonic enough; if flaky, pad with sequential suffix in test only.
		msg := &MessageInfo{
			ID: mid, SessionID: sid, Role: RoleUser, CreatedAt: now + int64(i),
		}
		if err := s.CreateMessage(msg); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, mid)
	}
	return sid, ids
}

func TestGetMessagePage_ExactLimit_HasMoreOlderFalse(t *testing.T) {
	s := setupStore(t)
	sid, ids := seedSession(t, s, 5)
	page, err := s.GetMessagePage(sid, "", "", 5)
	if err != nil {
		t.Fatal(err)
	}
	if page.HasMoreOlder {
		t.Fatal("expected hasMoreOlder=false when total==limit")
	}
	if page.HasMoreNewer {
		t.Fatal("expected hasMoreNewer=false on latest page")
	}
	if len(page.Items) != 5 {
		t.Fatalf("got %d items", len(page.Items))
	}
	if page.Items[0].Info.ID != ids[0] || page.Items[4].Info.ID != ids[4] {
		t.Fatal("latest page should be full ascending range")
	}
}

func TestGetMessagePage_LimitPlusOne_HasMoreOlderTrue(t *testing.T) {
	s := setupStore(t)
	sid, ids := seedSession(t, s, 6)
	page, err := s.GetMessagePage(sid, "", "", 5)
	if err != nil {
		t.Fatal(err)
	}
	if !page.HasMoreOlder {
		t.Fatal("expected hasMoreOlder=true")
	}
	if len(page.Items) != 5 {
		t.Fatalf("got %d", len(page.Items))
	}
	if page.Items[0].Info.ID != ids[1] {
		t.Fatalf("latest 5 should start at ids[1], got %s", page.Items[0].Info.ID)
	}
}

func TestGetMessagePage_BeforeAndAfter_RoundTrip(t *testing.T) {
	s := setupStore(t)
	sid, ids := seedSession(t, s, 10)
	// Window around middle: load before ids[5] with limit 3 → ids[2],ids[3],ids[4]
	older, err := s.GetMessagePage(sid, ids[5], "", 3)
	if err != nil {
		t.Fatal(err)
	}
	if len(older.Items) != 3 || older.Items[0].Info.ID != ids[2] {
		t.Fatalf("older page unexpected: %+v", idsOf(older))
	}
	if !older.HasMoreOlder {
		t.Fatal("ids[0],ids[1] remain")
	}
	newer, err := s.GetMessagePage(sid, "", ids[4], 3)
	if err != nil {
		t.Fatal(err)
	}
	if len(newer.Items) != 3 || newer.Items[0].Info.ID != ids[5] {
		t.Fatalf("newer page unexpected: %+v", idsOf(newer))
	}
	if !newer.HasMoreNewer {
		t.Fatal("ids[8],ids[9] remain after taking 3 from ids[5..]")
	}
}

func TestGetMessagesAround(t *testing.T) {
	s := setupStore(t)
	sid, ids := seedSession(t, s, 10)
	page, err := s.GetMessagesAround(sid, ids[5], 2)
	if err != nil {
		t.Fatal(err)
	}
	want := []MessageID{ids[3], ids[4], ids[5], ids[6], ids[7]}
	got := idsOf(page)
	if len(got) != 5 {
		t.Fatalf("got %v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("i=%d want %s got %s", i, want[i], got[i])
		}
	}
	if !page.HasMoreOlder || !page.HasMoreNewer {
		t.Fatal("both sides should have more")
	}
}

func TestGetMessagesAround_Oldest(t *testing.T) {
	s := setupStore(t)
	sid, ids := seedSession(t, s, 5)
	page, err := s.GetMessagesAround(sid, ids[0], 2)
	if err != nil {
		t.Fatal(err)
	}
	if page.HasMoreOlder {
		t.Fatal("oldest target: hasMoreOlder=false")
	}
	if !page.HasMoreNewer {
		t.Fatal("hasMoreNewer should be true")
	}
	if page.Items[0].Info.ID != ids[0] {
		t.Fatal("must include target as first")
	}
}

func idsOf(p *MessagePage) []MessageID {
	out := make([]MessageID, len(p.Items))
	for i, m := range p.Items {
		out[i] = m.Info.ID
	}
	return out
}
```

- [ ] **Step 2: Run tests — expect FAIL**

```bash
go test ./internal/session/ -run MessagePage -count=1
```

Expected: undefined `MessagePage` / `GetMessagePage` / `GetMessagesAround`

- [ ] **Step 3: Implement types + Store methods**

Create `internal/session/message_page.go`:

```go
package session

// MessagePage is the HTTP/UI pagination envelope.
// Items are always sorted by id ascending.
type MessagePage struct {
	Items         []*MessageWithParts `json:"items"`
	HasMoreOlder  bool                `json:"hasMoreOlder"`
	HasMoreNewer  bool                `json:"hasMoreNewer"`
}
```

In `store.go`, add (reuse existing SQL shapes; fetch `limit+1`):

```go
// GetMessagePage returns a cursor page for UI.
// - before=="" && after=="" → latest `limit` messages; HasMoreNewer=false
// - before!=\"\" → id < before; sets HasMoreOlder via limit+1; HasMoreNewer left false (caller keeps prior)
// - after!=\"\" → id > after; sets HasMoreNewer; HasMoreOlder false
// before and after must not both be set (caller/HTTP enforces).
func (s *Store) GetMessagePage(sessionID SessionID, before, after MessageID, limit int) (*MessagePage, error) {
	if limit <= 0 {
		limit = 50
	}
	fetch := limit + 1
	page := &MessagePage{Items: []*MessageWithParts{}}

	if after != "" {
		rows, err := s.GetMessagesAfter(sessionID, after, fetch)
		if err != nil {
			return nil, err
		}
		if len(rows) > limit {
			page.HasMoreNewer = true
			rows = rows[:limit]
		}
		page.Items = rows
		return page, nil
	}

	rows, err := s.GetMessages(sessionID, before, fetch)
	if err != nil {
		return nil, err
	}
	if len(rows) > limit {
		page.HasMoreOlder = true
		if before == "" {
			// latest page: GetMessages returned oldest-of-latest-fetch first;
			// drop the extra oldest row (index 0) so Items are the newest `limit`.
			rows = rows[1:]
		} else {
			// before page: GetMessages already returns the N immediately before cursor ASC;
			// with limit+1 the extra is the oldest; drop index 0.
			rows = rows[1:]
		}
	}
	page.Items = rows
	if before == "" {
		page.HasMoreNewer = false
	}
	return page, nil
}

func (s *Store) GetMessagesAround(sessionID SessionID, around MessageID, limit int) (*MessagePage, error) {
	if limit <= 0 {
		limit = 50
	}
	target, err := s.GetMessage(around)
	if err != nil {
		return nil, err
	}
	if target == nil || target.Info.SessionID != sessionID {
		return nil, nil // handler → 404
	}
	older, err := s.GetMessagePage(sessionID, around, "", limit)
	if err != nil {
		return nil, err
	}
	newer, err := s.GetMessagePage(sessionID, "", around, limit)
	if err != nil {
		return nil, err
	}
	items := make([]*MessageWithParts, 0, len(older.Items)+1+len(newer.Items))
	items = append(items, older.Items...)
	items = append(items, target)
	items = append(items, newer.Items...)
	return &MessagePage{
		Items:        items,
		HasMoreOlder: older.HasMoreOlder,
		HasMoreNewer: newer.HasMoreNewer,
	}, nil
}
```

**Critical trim rule for latest/`before` with limit+1:** existing `GetMessages` returns ASC of the DESC-limited set. Extra row is always the **oldest** in that set → drop `rows[0]` when `len > limit`. For `after`, extra is the **newest** → drop by `rows[:limit]`.

- [ ] **Step 4: Run tests — expect PASS**

```bash
go test ./internal/session/ -run 'MessagePage|MessagesAround' -count=1 -v
```

If ULID ordering in `seedSession` is flaky, change seed to use explicit ids `msg_0000000000000000000000000N` (lexicographic) instead of `id.NewMessageID()`.

- [ ] **Step 5: Commit**

```bash
git add internal/session/message_page.go internal/session/message_page_test.go internal/session/store.go
git commit -m "feat(session): message page envelope with limit+1 hasMore flags"
```

---

### Task 3: HTTP handlers (session + plan)

**Files:**
- Modify: `internal/server/session_routes.go` (`handleGetMessages`)
- Modify: `internal/server/plan_routes.go` (`handleGetPlanMessages`)

- [ ] **Step 1: Update `handleGetMessages`**

Replace body to:

```go
func (s *Server) handleGetMessages(w http.ResponseWriter, r *http.Request) {
	sessionID := session.SessionID(chi.URLParam(r, "sessionID"))
	ws, ok := s.requestWorkspaceForSession(w, r, sessionID)
	if !ok {
		return
	}
	before := session.MessageID(r.URL.Query().Get("before"))
	after := session.MessageID(r.URL.Query().Get("after"))
	around := session.MessageID(r.URL.Query().Get("around"))
	limit := 50

	n := 0
	if before != "" {
		n++
	}
	if after != "" {
		n++
	}
	if around != "" {
		n++
	}
	if n > 1 {
		http.Error(w, "before, after, and around are mutually exclusive", http.StatusBadRequest)
		return
	}

	var page *session.MessagePage
	var err error
	if around != "" {
		page, err = ws.Store.GetMessagesAround(sessionID, around, limit)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		if page == nil {
			http.Error(w, "message not found", http.StatusNotFound)
			return
		}
	} else {
		page, err = ws.Store.GetMessagePage(sessionID, before, after, limit)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
	}
	if page.Items == nil {
		page.Items = []*session.MessageWithParts{}
	}
	writeJSON(w, http.StatusOK, page)
}
```

Mirror the same logic in `handleGetPlanMessages` (resolve plan → sessionID first).

- [ ] **Step 2: Compile**

```bash
go test ./internal/server/ -count=1 -c -o NUL
go build ./internal/server/
```

Expected: success (or fix import/`MessagePage` references).

- [ ] **Step 3: Commit**

```bash
git add internal/server/session_routes.go internal/server/plan_routes.go
git commit -m "feat(api): return message page metadata and support around cursor"
```

---

### Task 4: Frontend API client

**Files:**
- Modify: `web/src/api/client.ts`

- [ ] **Step 1: Replace message list helpers**

```ts
export interface MessagePage {
  items: MessageWithParts[];
  hasMoreOlder: boolean;
  hasMoreNewer: boolean;
}

export function getMessages(sessionId: string, before?: string): Promise<MessagePage> {
  const params = before ? `?before=${encodeURIComponent(before)}` : '';
  return fetchAPI(`/session/${sessionId}/message${params}`);
}

export function getMessagesAfter(sessionId: string, after: string): Promise<MessagePage> {
  return fetchAPI(`/session/${sessionId}/message?after=${encodeURIComponent(after)}`);
}

export function getMessagesAround(sessionId: string, around: string): Promise<MessagePage> {
  return fetchAPI(`/session/${sessionId}/message?around=${encodeURIComponent(around)}`);
}
```

Also update plan message helpers if they exist (search `plan/.../message` in `client.ts`) to the same `MessagePage` shape.

- [ ] **Step 2: Typecheck call sites will fail until Task 5–7 — that is expected. Commit client types first only if plan helpers updated in same commit; otherwise fold into Task 5.**

Prefer committing with session context updates in Task 5 to keep `tsc` green, **or** commit client alone knowing intermediate break. Prefer **one commit with client + session.tsx** in Task 5.

---

### Task 5: message-pagination helpers + session context window

**Files:**
- Modify: `web/src/lib/message-pagination.ts`
- Modify: `web/src/context/session.tsx`

- [ ] **Step 1: Rewrite `message-pagination.ts`**

```ts
import type { MessageWithParts } from '../api/client';

export const MESSAGE_PAGE_SIZE = 50;

export function filterSessionMessages(
  msgs: MessageWithParts[],
  sessionId: string,
): MessageWithParts[] {
  return msgs.filter(
    (m) => m.info.sessionId === sessionId && !m.info.id.startsWith('temp-'),
  );
}

export function oldestMessageId(msgs: MessageWithParts[], sessionId: string): string | undefined {
  return filterSessionMessages(msgs, sessionId)[0]?.info.id;
}

export function newestMessageId(msgs: MessageWithParts[], sessionId: string): string | undefined {
  const filtered = filterSessionMessages(msgs, sessionId);
  return filtered[filtered.length - 1]?.info.id;
}

/** Remove hasMoreFromLatestFetch — do not reintroduce length-based guesses. */
```

- [ ] **Step 2: Update `session.tsx` signals & API**

Replace:

```ts
const [hasMore, setHasMore] = createSignal(true);
const [loadingMore, setLoadingMore] = createSignal(false);
```

With:

```ts
const [hasMoreOlder, setHasMoreOlder] = createSignal(false);
const [hasMoreNewer, setHasMoreNewer] = createSignal(false);
const [loadingOlder, setLoadingOlder] = createSignal(false);
const [loadingNewer, setLoadingNewer] = createSignal(false);
const [locating, setLocating] = createSignal(false);
```

Remove `syncHasMoreFromLatestFetch` / `hasMoreFromLatestFetch` imports.

Every `getMessages(...)` call site that previously did `setMessages(msgs)` must become:

```ts
const page = await getMessages(sess.id);
setMessages(page.items);
setHasMoreOlder(page.hasMoreOlder);
setHasMoreNewer(false); // latest window
```

**Tail merge rule:** when applying latest-page refresh while `!hasMoreNewer()` (at tail), use `mergeMessages` but **do not** change `hasMoreOlder`. When `hasMoreNewer()` is true (scrolled away), do **not** replace the window with latest page on poll; only `getMessagesAfter(newest)` for the “new messages” hint / optional append path already used — if poll currently calls full `getMessages`, gate it:

```ts
if (!hasMoreNewer()) {
  const page = await getMessages(sessionId);
  setMessages((prev) => mergeMessages(prev, page.items));
  // keep hasMoreOlder unchanged
} else {
  const newest = newestMessageId(messagesRaw(), sessionId);
  if (newest) {
    const page = await getMessagesAfter(sessionId, newest);
    if (page.items.length > 0) setHasMoreNewer(true);
  }
}
```

`loadMoreMessages` → rename behavior to older:

```ts
async function loadMoreOlderMessages() {
  const sess = activeSession();
  if (!sess || loadingOlder() || !hasMoreOlder()) return;
  const oldestId = oldestMessageId(messagesRaw(), sess.id);
  if (!oldestId) { setHasMoreOlder(false); return; }
  setLoadingOlder(true);
  try {
    const page = await getMessages(sess.id, oldestId);
    // prepend dedupe as today
    setMessages((prev) => {/* existing prepend logic using page.items */});
    setHasMoreOlder(page.hasMoreOlder);
  } finally {
    setLoadingOlder(false);
  }
}

async function loadMoreNewerMessages() {
  const sess = activeSession();
  if (!sess || loadingNewer() || !hasMoreNewer()) return;
  const newestId = newestMessageId(messagesRaw(), sess.id);
  if (!newestId) return;
  setLoadingNewer(true);
  try {
    const page = await getMessagesAfter(sess.id, newestId);
    setMessages((prev) => [...prev, ...page.items.filter(/* dedupe */)]);
    setHasMoreNewer(page.hasMoreNewer);
  } finally {
    setLoadingNewer(false);
  }
}

async function jumpToLatestMessages() {
  const sess = activeSession();
  if (!sess) return;
  const page = await getMessages(sess.id);
  setMessages(page.items);
  setHasMoreOlder(page.hasMoreOlder);
  setHasMoreNewer(false);
}

async function locateMessage(messageId: string): Promise<boolean> {
  const sess = activeSession();
  if (!sess) return false;
  if (messagesRaw().some((m) => m.info.id === messageId)) {
    return scrollToMessage(messageId);
  }
  setLocating(true);
  try {
    const page = await getMessagesAround(sess.id, messageId);
    setMessages(page.items);
    setHasMoreOlder(page.hasMoreOlder);
    setHasMoreNewer(page.hasMoreNewer);
    // wait a tick for DOM
    await Promise.resolve();
    return scrollToMessage(messageId);
  } catch (e) {
    console.error(e);
    return false;
  } finally {
    setLocating(false);
  }
}
```

Export on context:

```ts
hasMoreMessages: hasMoreOlder, // keep alias for less churn OR rename to hasMoreOlderMessages
hasMoreOlderMessages: hasMoreOlder,
hasMoreNewerMessages: hasMoreNewer,
loadingMore: loadingOlder,
loadingOlder,
loadingNewer,
locating,
loadMoreMessages: loadMoreOlderMessages,
loadMoreNewerMessages,
jumpToLatestMessages,
locateMessage,
```

Prefer renaming UI to `hasMoreOlderMessages` and updating `message-list.tsx` in Task 6.

- [ ] **Step 3: Fix all compile errors in `session.tsx` from `MessagePage` shape**

Search for `.then((msgs)` / `await getMessages` / `getMessagesAfter` in the file and adapt.

- [ ] **Step 4: Commit**

```bash
git add web/src/api/client.ts web/src/lib/message-pagination.ts web/src/context/session.tsx
git commit -m "feat(web): session message window with authoritative hasMore flags"
```

---

### Task 6: Plan context parity

**Files:**
- Modify: `web/src/context/plan.tsx`
- Modify plan message client helpers if separate

- [ ] **Step 1: Mirror Task 5 window signals and locate/load newer/jump latest in `plan.tsx`**

Same rules: no `hasMoreFromLatestFetch`; trust API flags; `locateMessage` via plan message `around` endpoint.

- [ ] **Step 2: Commit**

```bash
git add web/src/context/plan.tsx web/src/api/client.ts
git commit -m "feat(web): plan message window parity with session pagination"
```

---

### Task 7: Message list UI + History

**Files:**
- Modify: `web/src/components/message-list.tsx`
- Modify: `web/src/components/plan-message-list.tsx`
- Modify: `web/src/components/prompt-history-sidebar.tsx`
- Modify: `web/src/pages/session.tsx` if History needs `locateMessage` prop

- [ ] **Step 1: Top/bottom chrome in `message-list.tsx`**

```tsx
<Show when={session.locating()}>
  <p class="...">正在定位…</p>
</Show>
<Show when={session.hasMoreOlderMessages()} fallback={
  <Show when={visibleMessages().length > 5}>
    <p>已是最早的消息</p>
  </Show>
}>
  <button disabled={session.loadingOlder()} onClick={() => session.loadMoreMessages()}>
    加载更早消息
  </button>
</Show>
```

Bottom (when `hasMoreNewerMessages()`):

```tsx
<button disabled={session.loadingNewer()} onClick={() => session.loadMoreNewerMessages()}>
  加载更新消息
</button>
<button onClick={() => session.jumpToLatestMessages()}>跳到最新</button>
```

Reuse existing floating “跳到最新” if present — wire to `jumpToLatestMessages`.

- [ ] **Step 2: History sidebar**

```ts
const session = useSession(); // or pass locate via props if sidebar outside provider

const handleSelect = async (messageId: string) => {
  const ok = await session.locateMessage(messageId);
  if (!ok) {
    // optional: toast — console.error minimum
    console.warn('failed to locate message', messageId);
  }
  props.onClose();
};
```

If sidebar cannot call `useSession`, add `onSelectMessage: (id) => void` prop from `pages/session.tsx` that calls `locateMessage`.

- [ ] **Step 3: Mirror plan list + plan history if any**

- [ ] **Step 4: Commit**

```bash
git add web/src/components/message-list.tsx web/src/components/plan-message-list.tsx web/src/components/prompt-history-sidebar.tsx web/src/pages/session.tsx
git commit -m "feat(web): history locate via around window and bidirectional load UI"
```

---

### Task 8: Retry / note button visibility

**Files:**
- Modify: `web/src/components/message-item.tsx`
- Modify: `web/src/components/message-list.tsx` / `plan-message-list.tsx`（统一 `retryDisabled` 传给笔记）

- [ ] **Step 1: Fix `actionBtnClass`**

```ts
const actionBtnClass = `p-1.5 rounded-md transition opacity-0 group-hover:opacity-100 disabled:pointer-events-none disabled:cursor-not-allowed
  text-zinc-400 hover:text-[color:var(--accent)] hover:bg-[color:var(--accent-soft)] bg-[color:var(--bg-elevated)]`;
```

Remove `disabled:opacity-40`.

- [ ] **Step 2: Disable note button with same busy flag**

```tsx
<button
  disabled={sendingToNote() || props.retryDisabled?.()}
  class={`${actionBtnClass} ${noteSaved() ? '... opacity-100' : ''} ${sendingToNote() ? 'opacity-60' : ''}`}
>
```

When `noteSaved()`, keep `opacity-100` success feedback (overrides hover hide intentionally).

- [ ] **Step 3: Commit**

```bash
git add web/src/components/message-item.tsx
git commit -m "fix(web): keep retry and note actions hover-consistent while busy"
```

---

### Task 9: Verification

- [ ] **Step 1: Backend tests**

```bash
go test ./internal/session/ -run 'MessagePage|MessagesAround' -count=1 -v
```

Expected: PASS

- [ ] **Step 2: Frontend typecheck / build**

```bash
cd web && npm run build
```

Expected: success

- [ ] **Step 3: Manual checklist (from spec §7)**

1. 会话 >50 条：发新消息后仍显示「加载更早消息」
2. History 未加载消息：定位成功并高亮
3. around 后可向上/向下加载；跳到最新重置
4. 发送后 agent 运行中：重试与笔记均 hover 才见

- [ ] **Step 4: Final commit if any fixups**

```bash
git add -u
git commit -m "fix: message window loading verification follow-ups"
```

---

## Spec coverage self-check

| Spec requirement | Task |
|------------------|------|
| Dual hasMore state machine | 5, 6 |
| limit+1 authoritative flags | 2, 3 |
| around single-read window | 2, 3, 5, 7 |
| `(session_id,id)` index | 1 |
| No frontend length guess | 5 |
| Tail merge keeps hasMoreOlder | 5 |
| History locate | 7 |
| Button visibility | 8 |
| Store tests exact/full/around | 2, 9 |
| Plan parity | 3, 6, 7 |

## Placeholder scan

None intentional. If `seedSession` ULID order flakes, use zero-padded explicit ids in the test helper (documented in Task 2 Step 4).
