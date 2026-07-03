import { Index, Show, For, createEffect, on, onMount, onCleanup, createSignal, createMemo } from 'solid-js';
import { useSession } from '../context/session';
import MessageItem from './message-item';
import { saveScroll, getScroll } from '../lib/scroll-memory';

function isToolResultMessage(msg: any): boolean {
  if (msg?.info?.role !== 'user') return false;
  const parts = msg.parts || [];
  return parts.length > 0 && parts.every((p: any) => p.type === 'tool');
}

function isEmptyInProgress(msg: any): boolean {
  if (msg?.info?.role !== 'assistant') return false;
  if (msg.info.finish || msg.info.error) return false;
  return (msg.parts || []).length === 0;
}

// ── Virtual list constants ──
const ESTIMATED_ITEM_HEIGHT = 120;  // initial estimate per message
const OVERSCAN = 8;                  // extra items rendered above/below viewport

export default function MessageList() {
  const session = useSession();
  let scrollRef: HTMLDivElement | undefined;
  let bottomAnchor: HTMLDivElement | undefined;
  let restored = false;
  const [isScrolledUp, setIsScrolledUp] = createSignal(false);
  const [unreadCount, setUnreadCount] = createSignal(0);
  const [stickToBottom, setStickToBottom] = createSignal(true);

  // ── Virtual list state ──
  // Measured heights keyed by message index (index in visibleMessages).
  const heightCache = new Map<number, number>();
  // Total measured content height of all items (including unmeasured).
  const [totalHeight, setTotalHeight] = createSignal(0);
  // Range of rendered items [start, end).
  const [renderRange, setRenderRange] = createSignal({ start: 0, end: 0 });
  // Force re-render trigger for virtual list recalculation.
  const [vlistTick, setVlistTick] = createSignal(0);

  // ── Load-more guard ──
  // Track whether we are currently prepending so we can preserve scroll.
  let prepending = false;
  let prependOldHeight = 0;

  const scrollKey = () => {
    const id = session.activeSession()?.id || '';
    return id ? `chat:${id}` : '';
  };

  const visibleMessages = () => {
    const activeId = session.activeSession()?.id;
    return session.messages()
      .filter((msg: any) => msg?.info?.sessionId === activeId)
      .filter((msg: any) => !isToolResultMessage(msg) && !isEmptyInProgress(msg));
  };

  // ── Virtual list: compute range based on scroll position ──
  const computeRange = () => {
    if (!scrollRef) return { start: 0, end: 0 };
    const count = visibleMessages().length;
    if (count === 0) return { start: 0, end: 0 };

    const scrollTop = scrollRef.scrollTop;
    const viewportHeight = scrollRef.clientHeight;

    // Find start index by accumulating heights
    let start = 0;
    let accumulated = 0;
    for (let i = 0; i < count; i++) {
      const h = heightCache.get(i) ?? ESTIMATED_ITEM_HEIGHT;
      if (accumulated + h > scrollTop - ESTIMATED_ITEM_HEIGHT * OVERSCAN) {
        start = i;
        break;
      }
      accumulated += h;
    }

    // Find end index
    let end = start;
    let offset = accumulated;
    for (let i = start; i < count; i++) {
      const h = heightCache.get(i) ?? ESTIMATED_ITEM_HEIGHT;
      offset += h;
      end = i + 1;
      if (offset > scrollTop + viewportHeight + ESTIMATED_ITEM_HEIGHT * OVERSCAN) {
        break;
      }
    }

    return { start, end: Math.min(end, count) };
  };

  // Recalculate range when messages change, scroll changes, or tick fires.
  const recalcRange = () => {
    const range = computeRange();
    setRenderRange(range);

    // Update total height
    const count = visibleMessages().length;
    let total = 0;
    for (let i = 0; i < count; i++) {
      total += heightCache.get(i) ?? ESTIMATED_ITEM_HEIGHT;
    }
    setTotalHeight(total);
  };

  // Get the top offset (cumulative height) of a given index.
  const getTopOffset = (index: number): number => {
    let offset = 0;
    for (let i = 0; i < index; i++) {
      offset += heightCache.get(i) ?? ESTIMATED_ITEM_HEIGHT;
    }
    return offset;
  };

  // Measure an item's actual height after render.
  const measureItem = (index: number, el: HTMLElement | undefined) => {
    if (!el) return;
    const h = el.getBoundingClientRect().height;
    if (h > 0 && heightCache.get(index) !== h) {
      heightCache.set(index, h);
      recalcRange();
    }
  };

  // Detect whether the user is near the bottom (within 80px threshold).
  const checkNearBottom = () => {
    if (!scrollRef) return false;
    return scrollRef.scrollHeight - scrollRef.scrollTop - scrollRef.clientHeight < 80;
  };

  // Track scroll position and update stickiness
  onMount(() => {
    if (!scrollRef) return;
    const handler = () => {
      if (!scrollRef) return;
      const key = scrollKey();
      if (key) saveScroll(key, scrollRef.scrollTop);

      const nearBottom = checkNearBottom();
      setIsScrolledUp(!nearBottom);
      setStickToBottom(nearBottom);
      if (nearBottom) {
        setUnreadCount(0);
      }
      // Recalculate virtual list range on scroll
      recalcRange();
    };
    scrollRef.addEventListener('scroll', handler, { passive: true });
    onCleanup(() => scrollRef?.removeEventListener('scroll', handler));
  });

  // Restore scroll once messages first appear after mount/navigation.
  createEffect(on(
    () => visibleMessages().length,
    (count) => {
      if (restored || !scrollRef || count === 0) return;
      const key = scrollKey();
      const saved = key ? getScroll(key) : 0;
      requestAnimationFrame(() => {
        if (!scrollRef) return;
        if (saved > 0) {
          scrollRef.scrollTop = saved;
        } else {
          bottomAnchor?.scrollIntoView({ behavior: 'instant' });
        }
        restored = true;
        recalcRange();
      });
    },
  ));

  // When the session changes, reset state and stick to bottom.
  createEffect(on(
    () => session.activeSession()?.id,
    () => {
      restored = false;
      setStickToBottom(true);
      setIsScrolledUp(false);
      setUnreadCount(0);
      heightCache.clear();
    },
  ));

  // Auto-scroll when new content arrives during streaming.
  createEffect(on(
    () => {
      const msgs = session.messages();
      const last = msgs[msgs.length - 1];
      let tailMark = 0;
      if (last?.parts) {
        for (const p of last.parts) {
          if (p.updatedAt > tailMark) tailMark = p.updatedAt;
        }
      }
      const loadingKey = session.loading() || session.hasRunningTools() ? '1' : '0';
      return msgs.length + ':' + tailMark + ':' + loadingKey;
    },
    (_curr, prev) => {
      if (!scrollRef) return;
      if (prev === undefined && !restored) return;

      // When prepending older messages, restore scroll position
      if (prepending) {
        prepending = false;
        // Keep visual position stable by adjusting scrollTop for the new content above
        if (scrollRef) {
          scrollRef.scrollTop = scrollRef.scrollTop + (scrollRef.scrollHeight - prependOldHeight);
        }
        recalcRange();
        return;
      }

      if (stickToBottom()) {
        requestAnimationFrame(() => {
          bottomAnchor?.scrollIntoView({ behavior: 'instant' });
        });
      } else {
        const count = visibleMessages().length;
        setUnreadCount(Math.max(0, count));
      }
      recalcRange();
    },
  ));

  // Recalculate range when vlistTick changes (e.g. after loadMore).
  createEffect(on(vlistTick, () => {
    requestAnimationFrame(() => recalcRange());
  }));

  const scrollToBottom = () => {
    if (bottomAnchor) {
      bottomAnchor.scrollIntoView({ behavior: 'smooth' });
    }
    setStickToBottom(true);
    setIsScrolledUp(false);
    setUnreadCount(0);
  };

  // Load more messages (scroll up)
  const handleLoadMore = async () => {
    if (!scrollRef) return;
    prepending = true;
    prependOldHeight = scrollRef.scrollHeight;
    await session.loadMoreMessages();
    setVlistTick((t) => t + 1);
  };

  // Memo-ized virtual items list for rendering
  const virtualItems = createMemo(() => {
    // Depend on renderRange and vlistTick to recompute
    const range = renderRange();
    vlistTick(); // track dependency
    const items: { index: number; top: number }[] = [];
    for (let i = range.start; i < range.end; i++) {
      items.push({ index: i, top: getTopOffset(i) });
    }
    return items;
  });

  return (
    <div ref={scrollRef} class="flex-1 overflow-y-auto relative">
        {/* Load-more button at the top */}
        <Show when={visibleMessages().length > 0}>
          <div class="max-w-3xl mx-auto px-4 md:px-6 pt-4">
            <Show
              when={session.hasMoreMessages()}
              fallback={
                <Show when={visibleMessages().length > 5}>
                  <p class="text-center text-[11px] text-zinc-600 py-2">已是最早的消息</p>
                </Show>
              }
            >
              <button
                type="button"
                onClick={handleLoadMore}
                disabled={session.loadingMore()}
                class="w-full flex items-center justify-center gap-2 py-2.5 rounded-lg
                       border border-[color:var(--border-subtle)] bg-[color:var(--bg-elevated)]
                       text-[12px] text-zinc-400 hover:text-zinc-200 hover:bg-[color:var(--bg-hover)]
                       transition-colors duration-150 disabled:opacity-50"
              >
                <Show
                  when={session.loadingMore()}
                  fallback={
                    <svg class="w-3.5 h-3.5" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2">
                      <path stroke-linecap="round" stroke-linejoin="round" d="M5 14l7-7 7 7" />
                    </svg>
                  }
                >
                  <div class="w-3.5 h-3.5 border-[1.5px] border-current border-t-transparent rounded-full animate-spin" />
                </Show>
                {session.loadingMore() ? '加载中...' : '加载更早消息'}
              </button>
            </Show>
          </div>
        </Show>

        {/* Virtual list container */}
        <div class="max-w-3xl mx-auto px-4 md:px-6 py-6 relative"
             style={{ height: visibleMessages().length > 0 ? `${totalHeight()}px` : 'auto' }}>
          {/* Empty state */}
          <Show when={visibleMessages().length === 0 && !session.loading()}>
            <div style={{ height: 'auto', position: 'relative' }}>
              <div class="flex flex-col items-center justify-center py-24 text-center">
                <div class="w-14 h-14 rounded-2xl bg-[color:var(--accent-soft)] border border-[color:var(--border-subtle)] flex items-center justify-center mb-4">
                  <svg class="w-6 h-6 text-[color:var(--accent)]" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="1.6">
                    <path stroke-linecap="round" stroke-linejoin="round" d="M8 12h.01M12 12h.01M16 12h.01M21 12c0 4.418-4.03 8-9 8a9.863 9.863 0 01-4.255-.949L3 20l1.395-3.72C3.512 15.042 3 13.574 3 12c0-4.418 4.03-8 9-8s9 3.582 9 8z" />
                  </svg>
                </div>
                <p class="text-[14px] font-medium text-zinc-300 mb-1">随时为您服务</p>
                <p class="text-[12px] text-zinc-500">描述任务、提问或粘贴错误信息。</p>
              </div>
            </div>
          </Show>

          {/* Virtual items */}
          <For each={virtualItems()}>
            {(item) => (
              <div
                style={{ position: 'absolute', top: `${item.top}px`, left: 0, right: 0, 'padding-left': '16px', 'padding-right': '16px' }}
                ref={(el) => measureItem(item.index, el)}
              >
                <MessageItem msg={visibleMessages()[item.index]!} />
              </div>
            )}
          </For>

          {/* Thinking indicator — positioned at the bottom of the virtual container */}
          <Show when={session.loading() || session.hasRunningTools()}>
            <div style={{ position: 'absolute', bottom: 0, left: 0, right: 0, 'padding-left': '16px', 'padding-right': '16px' }}>
              <div class="flex gap-3 animate-fade-in">
                <div class="w-7 h-7 shrink-0 rounded-lg bg-[color:var(--accent)] flex items-center justify-center shadow-sm">
                  <svg class="w-3.5 h-3.5 text-[color:var(--on-primary)]" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2.4">
                    <path stroke-linecap="round" stroke-linejoin="round" d="M13 10V3L4 14h7v7l9-11h-7z" />
                  </svg>
                </div>
                <div class="flex items-center py-1.5">
                  <div class="thinking-dots">
                    <span></span>
                    <span></span>
                    <span></span>
                  </div>
                </div>
              </div>
            </div>
          </Show>
        </div>

        {/* Bottom anchor for auto-scroll */}
        <div ref={bottomAnchor} />

        {/* Jump to latest button */}
        <Show when={isScrolledUp()}>
          <button
            onClick={scrollToBottom}
            class="fixed bottom-[180px] left-1/2 -translate-x-1/2 flex items-center gap-2 px-4 py-2 rounded-lg bg-[color:var(--accent)] hover:bg-[color:var(--accent-hover)] text-[color:var(--on-primary)] text-sm font-medium shadow-lg transition-all animate-fade-in"
            title="跳转到最新消息"
          >
            <svg class="w-4 h-4" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2">
              <path stroke-linecap="round" stroke-linejoin="round" d="M19 14l-7 7m0 0l-7-7m7 7V3" />
            </svg>
            跳到最新
            <Show when={unreadCount() > 0}>
              <span class="ml-1 px-2 py-0.5 bg-red-500 rounded-full text-xs font-bold">
                {unreadCount()}
              </span>
            </Show>
          </button>
        </Show>
    </div>
  );
}
