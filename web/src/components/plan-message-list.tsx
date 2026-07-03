import { Index, Show, For, createEffect, on, onMount, onCleanup, createSignal, createMemo } from 'solid-js';
import { usePlan } from '../context/plan';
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
const ESTIMATED_ITEM_HEIGHT = 120;
const OVERSCAN = 8;

export default function PlanMessageList() {
  const plan = usePlan();
  let scrollRef: HTMLDivElement | undefined;
  let bottomAnchor: HTMLDivElement | undefined;
  let restored = false;
  const [isScrolledUp, setIsScrolledUp] = createSignal(false);
  const [unreadCount, setUnreadCount] = createSignal(0);
  const [stickToBottom, setStickToBottom] = createSignal(true);

  // ── Virtual list state ──
  const heightCache = new Map<number, number>();
  const [totalHeight, setTotalHeight] = createSignal(0);
  const [renderRange, setRenderRange] = createSignal({ start: 0, end: 0 });
  const [vlistTick, setVlistTick] = createSignal(0);

  let prepending = false;
  let prependOldHeight = 0;

  const scrollKey = () => {
    const id = plan.activePlan()?.id || '';
    return id ? `plan:${id}` : '';
  };

  const visibleMessages = () => {
    const activeId = plan.activePlan()?.sessionId;
    return plan.messages()
      .filter((msg: any) => msg?.info?.sessionId === activeId)
      .filter((msg: any) => !isToolResultMessage(msg) && !isEmptyInProgress(msg));
  };

  const computeRange = () => {
    if (!scrollRef) return { start: 0, end: 0 };
    const count = visibleMessages().length;
    if (count === 0) return { start: 0, end: 0 };

    const scrollTop = scrollRef.scrollTop;
    const viewportHeight = scrollRef.clientHeight;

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

  const recalcRange = () => {
    const range = computeRange();
    setRenderRange(range);
    const count = visibleMessages().length;
    let total = 0;
    for (let i = 0; i < count; i++) {
      total += heightCache.get(i) ?? ESTIMATED_ITEM_HEIGHT;
    }
    setTotalHeight(total);
  };

  const getTopOffset = (index: number): number => {
    let offset = 0;
    for (let i = 0; i < index; i++) {
      offset += heightCache.get(i) ?? ESTIMATED_ITEM_HEIGHT;
    }
    return offset;
  };

  const measureItem = (index: number, el: HTMLElement | undefined) => {
    if (!el) return;
    const h = el.getBoundingClientRect().height;
    if (h > 0 && heightCache.get(index) !== h) {
      heightCache.set(index, h);
      recalcRange();
    }
  };

  const checkNearBottom = () => {
    if (!scrollRef) return false;
    return scrollRef.scrollHeight - scrollRef.scrollTop - scrollRef.clientHeight < 80;
  };

  onMount(() => {
    if (!scrollRef) return;
    const handler = () => {
      if (!scrollRef) return;
      const key = scrollKey();
      if (key) saveScroll(key, scrollRef.scrollTop);
      const nearBottom = checkNearBottom();
      setIsScrolledUp(!nearBottom);
      setStickToBottom(nearBottom);
      if (nearBottom) setUnreadCount(0);
      recalcRange();
    };
    scrollRef.addEventListener('scroll', handler, { passive: true });
    onCleanup(() => scrollRef?.removeEventListener('scroll', handler));
  });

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

  createEffect(on(
    () => plan.activePlan()?.id,
    () => {
      restored = false;
      setStickToBottom(true);
      setIsScrolledUp(false);
      setUnreadCount(0);
      heightCache.clear();
    },
  ));

  createEffect(on(
    () => {
      const msgs = plan.messages();
      const last = msgs[msgs.length - 1];
      let tailMark = 0;
      if (last?.parts) {
        for (const p of last.parts) {
          if (p.updatedAt > tailMark) tailMark = p.updatedAt;
        }
      }
      const loadingKey = plan.loading() ? '1' : '0';
      return msgs.length + ':' + tailMark + ':' + loadingKey;
    },
    (_curr, prev) => {
      if (!scrollRef) return;
      if (prev === undefined && !restored) return;

      if (prepending) {
        prepending = false;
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

  createEffect(on(vlistTick, () => {
    requestAnimationFrame(() => recalcRange());
  }));

  const scrollToBottom = () => {
    if (bottomAnchor) bottomAnchor.scrollIntoView({ behavior: 'smooth' });
    setStickToBottom(true);
    setIsScrolledUp(false);
    setUnreadCount(0);
  };

  const handleLoadMore = async () => {
    if (!scrollRef) return;
    prepending = true;
    prependOldHeight = scrollRef.scrollHeight;
    await plan.loadMoreMessages();
    setVlistTick((t) => t + 1);
  };

  const virtualItems = createMemo(() => {
    const range = renderRange();
    vlistTick();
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
          <div class="max-w-3xl mx-auto px-3 sm:px-4 md:px-6 pt-4">
            <Show
              when={plan.hasMoreMessages()}
              fallback={
                <Show when={visibleMessages().length > 5}>
                  <p class="text-center text-[11px] text-zinc-600 py-2">已是最早的消息</p>
                </Show>
              }
            >
              <button
                type="button"
                onClick={handleLoadMore}
                disabled={plan.loadingMore()}
                class="w-full flex items-center justify-center gap-2 py-2.5 rounded-lg
                       border border-[color:var(--border-subtle)] bg-[color:var(--bg-elevated)]
                       text-[12px] text-zinc-400 hover:text-zinc-200 hover:bg-[color:var(--bg-hover)]
                       transition-colors duration-150 disabled:opacity-50"
              >
                <Show
                  when={plan.loadingMore()}
                  fallback={
                    <svg class="w-3.5 h-3.5" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2">
                      <path stroke-linecap="round" stroke-linejoin="round" d="M5 14l7-7 7 7" />
                    </svg>
                  }
                >
                  <div class="w-3.5 h-3.5 border-[1.5px] border-current border-t-transparent rounded-full animate-spin" />
                </Show>
                {plan.loadingMore() ? '加载中...' : '加载更早消息'}
              </button>
            </Show>
          </div>
        </Show>

        {/* Virtual list container */}
        <div class="max-w-3xl mx-auto px-3 sm:px-4 md:px-6 py-4 sm:py-6 relative"
             style={{ height: visibleMessages().length > 0 ? `${totalHeight()}px` : 'auto' }}>
          {/* Empty state */}
          <Show when={visibleMessages().length === 0 && !plan.loading()}>
            <div style={{ height: 'auto', position: 'relative' }}>
              <div class="flex flex-col items-center justify-center py-24 text-center">
                <div class="w-14 h-14 rounded-2xl bg-[color:var(--accent-soft)] border border-[color:var(--border-subtle)] flex items-center justify-center mb-4">
                  <svg class="w-6 h-6 text-[color:var(--accent)]" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="1.6">
                    <path stroke-linecap="round" stroke-linejoin="round" d="M9 12h6m-6 4h6m2 5H7a2 2 0 01-2-2V5a2 2 0 012-2h5.586a1 1 0 01.707.293l5.414 5.414a1 1 0 01.293.707V19a2 2 0 01-2 2z" />
                  </svg>
                </div>
                <p class="text-[14px] font-medium text-zinc-300 mb-1">开始规划</p>
                <p class="text-[12px] text-zinc-500">描述您的项目或需求以开始。</p>
              </div>
            </div>
          </Show>

          {/* Virtual items */}
          <For each={virtualItems()}>
            {(item) => (
              <div
                style={{ position: 'absolute', top: `${item.top}px`, left: 0, right: 0, 'padding-left': '12px', 'padding-right': '12px' }}
                ref={(el) => measureItem(item.index, el)}
              >
                <MessageItem msg={visibleMessages()[item.index]!} />
                <Show when={visibleMessages()[item.index]?.info?.role === 'assistant' && visibleMessages()[item.index]?.info?.error}>
                  <div class="flex gap-3">
                    <div class="w-7 h-7 shrink-0 rounded-lg bg-red-500/20 border border-red-500/30 flex items-center justify-center">
                      <svg class="w-3.5 h-3.5 text-red-400" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2.4">
                        <path stroke-linecap="round" stroke-linejoin="round" d="M12 9v4m0 4h.01M12 3a9 9 0 100 18A9 9 0 0012 3z" />
                      </svg>
                    </div>
                    <div class="flex-1 min-w-0 py-1">
                      <p class="text-[13px] text-red-400 font-medium">Agent 错误</p>
                      <p class="text-[12px] text-red-400/70 mt-0.5 break-all">{visibleMessages()[item.index]?.info?.error}</p>
                    </div>
                  </div>
                </Show>
              </div>
            )}
          </For>

          {/* Thinking indicator */}
          <Show when={plan.loading()}>
            <div style={{ position: 'absolute', bottom: 0, left: 0, right: 0, 'padding-left': '12px', 'padding-right': '12px' }}>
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
