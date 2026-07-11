import { Show, For, createEffect, on, onMount, onCleanup, createSignal } from 'solid-js';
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

export default function PlanMessageList() {
  const plan = usePlan();
  let scrollRef: HTMLDivElement | undefined;
  let bottomAnchor: HTMLDivElement | undefined;
  let restored = false;
  const [isScrolledUp, setIsScrolledUp] = createSignal(false);
  const [unreadCount, setUnreadCount] = createSignal(0);
  const [stickToBottom, setStickToBottom] = createSignal(true);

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
  const visibleMessageIds = () => visibleMessages().map((msg: any) => msg.info.id);
  const visibleMessageById = (id: string) => visibleMessages().find((msg: any) => msg.info.id === id);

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
    },
  ));

  createEffect(on(
    () => plan.viewPinned() || plan.locating(),
    (pinned) => {
      if (pinned) {
        setStickToBottom(false);
        setIsScrolledUp(true);
      }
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
      return `${msgs.length}:${tailMark}`;
    },
    (_curr, prev) => {
      if (!scrollRef) return;
      if (prev === undefined && !restored) return;
      if (plan.viewPinned() || plan.locating()) return;

      if (stickToBottom()) {
        requestAnimationFrame(() => {
          if (!scrollRef || !stickToBottom() || plan.viewPinned() || plan.locating()) return;
          scrollRef.scrollTop = scrollRef.scrollHeight;
        });
      } else {
        const count = visibleMessages().length;
        setUnreadCount(Math.max(0, count));
      }
    },
  ));

  const scrollToBottom = () => {
    if (bottomAnchor) bottomAnchor.scrollIntoView({ behavior: 'smooth' });
    setStickToBottom(true);
    setIsScrolledUp(false);
    setUnreadCount(0);
  };

  const handleLoadMore = async () => {
    if (!scrollRef) return;
    plan.pinView(3000);
    setStickToBottom(false);
    setIsScrolledUp(true);
    const prevScrollHeight = scrollRef.scrollHeight;
    const prevScrollTop = scrollRef.scrollTop;
    await plan.loadMoreMessages();
    requestAnimationFrame(() => {
      requestAnimationFrame(() => {
        if (!scrollRef) return;
        const delta = scrollRef.scrollHeight - prevScrollHeight;
        if (delta > 0) {
          scrollRef.scrollTop = prevScrollTop + delta;
        }
      });
    });
  };

  const handleLoadNewer = async () => {
    plan.pinView(3000);
    setStickToBottom(false);
    await plan.loadMoreNewerMessages();
  };

  return (
    <div ref={scrollRef} class="flex-1 overflow-y-auto relative">
        {/* Load-more button at the top */}
        <Show when={visibleMessages().length > 0}>
          <div class="max-w-3xl mx-auto px-3 sm:px-4 md:px-6 pt-4">
            <Show when={plan.locating()} fallback={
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
            }>
              <p class="flex items-center justify-center gap-2 py-2.5 text-[12px] text-[color:var(--accent)]">
                <span class="w-3.5 h-3.5 border-[1.5px] border-current border-t-transparent rounded-full animate-spin" />
                正在定位…
              </p>
            </Show>
          </div>
        </Show>

        <div class="max-w-3xl mx-auto px-3 sm:px-4 md:px-6 py-4 sm:py-6 relative">
          {/* Empty state */}
          <Show when={visibleMessages().length === 0 && !plan.loading()}>
            <div>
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

          <For each={visibleMessageIds()}>
            {(id) => (
              <Show when={visibleMessageById(id)}>
                {(msg) => (
                  <div class="px-3 sm:px-4">
                    <MessageItem
                      msg={msg()}
                      onRetry={(id) => plan.retryMessage(id)}
                      retryDisabled={() => plan.planning()}
                    />
                    <Show when={msg()?.info?.role === 'assistant' && msg()?.info?.error}>
                      <div class="flex gap-3">
                        <div class="w-7 h-7 shrink-0 rounded-lg bg-red-500/20 border border-red-500/30 flex items-center justify-center">
                          <svg class="w-3.5 h-3.5 text-red-400" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2.4">
                            <path stroke-linecap="round" stroke-linejoin="round" d="M12 9v4m0 4h.01M12 3a9 9 0 100 18A9 9 0 0012 3z" />
                          </svg>
                        </div>
                        <div class="flex-1 min-w-0 py-1">
                          <p class="text-[13px] text-red-400 font-medium">Agent 错误</p>
                          <p class="text-[12px] text-red-400/70 mt-0.5 break-all">{msg()?.info?.error}</p>
                        </div>
                      </div>
                    </Show>
                  </div>
                )}
              </Show>
            )}
          </For>

          <Show when={plan.loading()}>
            <div class="px-3 sm:px-4">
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

          <Show when={plan.hasMoreNewerMessages() && !plan.locating()}>
            <div class="px-3 sm:px-4 pt-2 pb-4">
              <button
                type="button"
                onClick={() => void handleLoadNewer()}
                disabled={plan.loadingNewer()}
                class="w-full flex items-center justify-center gap-2 py-2.5 rounded-lg
                       border border-[color:var(--border-subtle)] bg-[color:var(--bg-elevated)]
                       text-[12px] text-zinc-400 hover:text-zinc-200 hover:bg-[color:var(--bg-hover)]
                       transition-colors duration-150 disabled:opacity-50"
              >
                <Show
                  when={plan.loadingNewer()}
                  fallback={
                    <svg class="w-3.5 h-3.5" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2">
                      <path stroke-linecap="round" stroke-linejoin="round" d="M19 10l-7 7-7-7" />
                    </svg>
                  }
                >
                  <div class="w-3.5 h-3.5 border-[1.5px] border-current border-t-transparent rounded-full animate-spin" />
                </Show>
                {plan.loadingNewer() ? '加载中...' : '加载更新消息'}
              </button>
            </div>
          </Show>
        </div>

        <div ref={bottomAnchor} />

        {/* Jump to latest / pending newer */}
        <Show when={isScrolledUp() || plan.hasMoreNewerMessages()}>
          <button
            onClick={() => {
              if (plan.hasMoreNewerMessages()) {
                void plan.jumpToLatestMessages();
              } else {
                scrollToBottom();
              }
            }}
            class="fixed bottom-[180px] left-1/2 -translate-x-1/2 flex items-center gap-2 px-4 py-2 rounded-lg bg-[color:var(--accent)] hover:bg-[color:var(--accent-hover)] text-[color:var(--on-primary)] text-sm font-medium shadow-lg transition-all animate-fade-in"
            title="跳转到最新消息"
          >
            <svg class="w-4 h-4" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2">
              <path stroke-linecap="round" stroke-linejoin="round" d="M19 14l-7 7m0 0l-7-7m7 7V3" />
            </svg>
            <Show when={plan.hasMoreNewerMessages()} fallback={<>跳到最新</>}>
              有新消息 · 跳到最新
            </Show>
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
