import { Show, For, createEffect, on, onMount, onCleanup, createSignal } from 'solid-js';
import { useSession } from '../context/session';
import MessageItem from './message-item';
import { saveScroll } from '../lib/scroll-memory';

/** Collapsible card shown while the pre-summary (task context extraction) LLM runs. */
function PreSummaryCard(props: { phase: string | null }) {
  const [expanded, setExpanded] = createSignal(true);

  // Auto-collapse when completed so the card shrinks before disappearing.
  createEffect(() => {
    if (props.phase === 'completed') {
      setExpanded(false);
    } else if (props.phase === 'started') {
      setExpanded(true);
    }
  });

  return (
    <Show when={props.phase}>
      <div class="my-2 overflow-hidden px-4 animate-fade-in">
        <button
          type="button"
          onClick={() => setExpanded(!expanded())}
          class="flex items-center gap-2 w-full text-left text-[12px] px-2.5 py-1.5 rounded-md
                 bg-[color:var(--bg-elevated)] hover:bg-[color:var(--bg-hover)]
                 border border-[color:var(--border-subtle)]
                 transition-colors duration-150 group"
        >
          {/* Status icon */}
          <div class="flex-shrink-0">
            <Show
              when={props.phase === 'started'}
              fallback={
                <svg class="w-3.5 h-3.5 text-emerald-400" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2.5">
                  <path stroke-linecap="round" stroke-linejoin="round" d="M5 13l4 4L19 7" />
                </svg>
              }
            >
              <div class="w-3.5 h-3.5 border-[1.5px] border-[color:var(--accent)] border-t-transparent rounded-full animate-spin" />
            </Show>
          </div>

          <span class="text-zinc-300 font-medium shrink-0">提取任务上下文</span>

          <Show when={props.phase === 'started'}>
            <span class="text-zinc-500 text-[11px]">分析历史对话…</span>
          </Show>
          <Show when={props.phase === 'completed'}>
            <span class="text-zinc-500 text-[11px]">完成</span>
          </Show>

          <span class="flex-1" />

          <svg
            class={`w-3 h-3 text-zinc-600 transition-transform duration-200 shrink-0 ${expanded() ? 'rotate-90' : ''}`}
            fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2.2"
          >
            <path stroke-linecap="round" stroke-linejoin="round" d="M9 5l7 7-7 7" />
          </svg>
        </button>

        <Show when={expanded()}>
          <div class="mt-1.5 ml-2 space-y-1 text-[11px] text-zinc-500 px-2.5 py-2 rounded-md bg-[color:var(--bg-elevated)] border border-[color:var(--border-subtle)]">
            <Show
              when={props.phase === 'started'}
              fallback={<span>任务上下文提取完成，内容已合并到会话摘要中。</span>}
            >
              <div class="flex items-center gap-2">
                <div class="thinking-dots">
                  <span></span>
                  <span></span>
                  <span></span>
                </div>
                <span>正在从历史对话中提取与当前任务相关的上下文…</span>
              </div>
            </Show>
          </div>
        </Show>
      </div>
    </Show>
  );
}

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

export default function MessageList() {
  const session = useSession();
  let scrollRef: HTMLDivElement | undefined;
  let bottomAnchor: HTMLDivElement | undefined;
  let restored = false;
  const [isScrolledUp, setIsScrolledUp] = createSignal(false);
  const [unreadCount, setUnreadCount] = createSignal(0);
  const [stickToBottom, setStickToBottom] = createSignal(true);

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
  const visibleMessageIds = () => visibleMessages().map((msg: any) => msg.info.id);
  const visibleMessageById = (id: string) => visibleMessages().find((msg: any) => msg.info.id === id);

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
    };
    scrollRef.addEventListener('scroll', handler, { passive: true });
    onCleanup(() => scrollRef?.removeEventListener('scroll', handler));
  });

  // On initial load, show the latest page at the bottom. History locate and
  // load-more preserve/pin their own positions separately.
  createEffect(on(
    () => visibleMessages().length,
    (count) => {
      if (restored || !scrollRef || count === 0) return;
      requestAnimationFrame(() => {
        if (!scrollRef) return;
        scrollRef.scrollTop = scrollRef.scrollHeight;
        restored = true;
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
    },
  ));

  // When History locate pins the viewport, drop stick-to-bottom so auto-scroll cannot fight.
  createEffect(on(
    () => session.viewPinned() || session.locating(),
    (pinned) => {
      if (pinned) {
        setStickToBottom(false);
        setIsScrolledUp(true);
      }
    },
  ));

  // Stick-to-bottom on new messages / streaming growth.
  // Use scrollTop (not scrollIntoView) to avoid layout thrash / full-page flash.
  // Do NOT depend on loading()/hasRunningTools — those flip often during a run.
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
      return `${msgs.length}:${tailMark}`;
    },
    (_curr, prev) => {
      if (!scrollRef) return;
      if (prev === undefined && !restored) return;
      // Locate / load-more pin must win over stick-to-bottom.
      if (session.viewPinned() || session.locating()) return;

      if (stickToBottom()) {
        requestAnimationFrame(() => {
          if (!scrollRef || !stickToBottom() || session.viewPinned() || session.locating()) return;
          scrollRef.scrollTop = scrollRef.scrollHeight;
        });
      } else {
        const count = visibleMessages().length;
        setUnreadCount(Math.max(0, count));
      }
    },
  ));

  const scrollToBottom = () => {
    if (bottomAnchor) {
      bottomAnchor.scrollIntoView({ behavior: 'smooth' });
    }
    setStickToBottom(true);
    setIsScrolledUp(false);
    setUnreadCount(0);
  };

  const handleLoadMore = async () => {
    if (!scrollRef) return;
    // Suppress stick-to-bottom while prepending; otherwise length change snaps to bottom
    // and it looks like a refresh with "no messages loaded".
    session.pinView(3000);
    setStickToBottom(false);
    setIsScrolledUp(true);
    const prevScrollHeight = scrollRef.scrollHeight;
    const prevScrollTop = scrollRef.scrollTop;
    await session.loadMoreMessages();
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
    session.pinView(3000);
    setStickToBottom(false);
    await session.loadMoreNewerMessages();
  };

  return (
    <div ref={scrollRef} class="flex-1 overflow-y-auto overflow-x-hidden relative">
        {/* Load-more button at the top */}
        <Show when={visibleMessages().length > 0}>
          <div class="max-w-3xl mx-auto px-4 md:px-6 pt-4">
            <Show when={session.locating()} fallback={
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
            }>
              <p class="flex items-center justify-center gap-2 py-2.5 text-[12px] text-[color:var(--accent)]">
                <span class="w-3.5 h-3.5 border-[1.5px] border-current border-t-transparent rounded-full animate-spin" />
                正在定位…
              </p>
            </Show>
          </div>
        </Show>

        <div class="max-w-3xl mx-auto px-4 md:px-6 py-6 relative">
          {/* Empty state */}
          <Show when={visibleMessages().length === 0 && !session.loading()}>
            <div>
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

          <For each={visibleMessageIds()}>
            {(id) => (
              <Show when={visibleMessageById(id)}>
                {(msg) => (
                  <div class="px-4">
                    <MessageItem
                      msg={msg()}
                      onRetry={(id) => session.retryMessage(id)}
                      retryDisabled={() => session.loading() || session.hasRunningTools()}
                    />
                  </div>
                )}
              </Show>
            )}
          </For>

          {/* Pre-summary collapsible card — shows during task context extraction. */}
          <PreSummaryCard phase={session.preSummary()?.phase ?? null} />

          <Show when={session.loading() || session.hasRunningTools()}>
            <div class="px-4">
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

          <Show when={session.hasMoreNewerMessages() && !session.locating()}>
            <div class="px-4 pt-2 pb-4">
              <button
                type="button"
                onClick={() => void handleLoadNewer()}
                disabled={session.loadingNewer()}
                class="w-full flex items-center justify-center gap-2 py-2.5 rounded-lg
                       border border-[color:var(--border-subtle)] bg-[color:var(--bg-elevated)]
                       text-[12px] text-zinc-400 hover:text-zinc-200 hover:bg-[color:var(--bg-hover)]
                       transition-colors duration-150 disabled:opacity-50"
              >
                <Show
                  when={session.loadingNewer()}
                  fallback={
                    <svg class="w-3.5 h-3.5" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2">
                      <path stroke-linecap="round" stroke-linejoin="round" d="M19 10l-7 7-7-7" />
                    </svg>
                  }
                >
                  <div class="w-3.5 h-3.5 border-[1.5px] border-current border-t-transparent rounded-full animate-spin" />
                </Show>
                {session.loadingNewer() ? '加载中...' : '加载更新消息'}
              </button>
            </div>
          </Show>
        </div>

        {/* Bottom anchor for auto-scroll */}
        <div ref={bottomAnchor} />

        {/* Jump to latest / pending newer */}
        <Show when={isScrolledUp() || session.hasMoreNewerMessages() || session.hasPendingNewer()}>
          <button
            onClick={() => {
              if (session.hasMoreNewerMessages() || session.hasPendingNewer()) {
                void session.jumpToLatestMessages();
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
            <Show when={session.hasMoreNewerMessages() || session.hasPendingNewer()} fallback={<>跳到最新</>}>
              有新消息 · 跳到最新
            </Show>
          </button>
        </Show>
    </div>
  );
}
