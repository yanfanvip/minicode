import { createEffect, createSignal, For, on, onCleanup, onMount, Show } from 'solid-js';
import { useSession } from '../context/session';
import { getSessionTodo, type SessionTodoSnapshot } from '../api/client';

// Refresh cadence for the TODO panel. The list is written by the agent while it
// runs, so a few seconds of lag is enough to watch a multi-step task advance.
const REFRESH_MS = 5000;

const KIND_META: Record<string, { label: string; cls: string }> = {
  todo: { label: '待办', cls: 'text-sky-300 border-sky-500/30 bg-sky-500/10' },
  issue: { label: '问题', cls: 'text-rose-300 border-rose-500/30 bg-rose-500/10' },
  info: { label: '信息', cls: 'text-zinc-400 border-[color:var(--border-subtle)] bg-[color:var(--bg-elevated)]' },
};

function kindMeta(kind: string) {
  return KIND_META[kind] ?? KIND_META.info;
}

// TodoPill shows the session's TODO state: the running progress the agent wrote
// with task_summary(progress) and the open checklist recorded with
// task_summary(record) — the same scope the agent sees in its own context, so
// the user can tell whether a multi-step task is actually being tracked.
export default function TodoPill(props: { compact?: boolean } = {}) {
  const session = useSession();
  const [snapshot, setSnapshot] = createSignal<SessionTodoSnapshot | null>(null);
  const [open, setOpen] = createSignal(false);
  let rootRef: HTMLDivElement | undefined;

  const refresh = async (sessionId: string) => {
    try {
      const next = await getSessionTodo(sessionId);
      if (session.activeSession()?.id !== sessionId) return;
      // The payload is polled every few seconds; most ticks return identical
      // data. Comparing first avoids re-rendering the whole panel (and the
      // derived count/progress signals) on every tick.
      if (JSON.stringify(next) === JSON.stringify(snapshot())) return;
      setSnapshot(next);
    } catch {
      // Panel data is optional; keep whatever we already had.
    }
  };

  createEffect(on(
    () => session.activeSession()?.id ?? '',
    (id) => {
      if (!id) {
        setSnapshot(null);
        return;
      }
      void refresh(id);
    },
  ));

  onMount(() => {
    const timer = setInterval(() => {
      // A hidden tab would otherwise poll the DB-backed endpoint every few
      // seconds for hours. Refresh immediately when it becomes visible again.
      if (document.visibilityState === 'hidden') return;
      const id = session.activeSession()?.id;
      if (id) void refresh(id);
    }, REFRESH_MS);
    const onVisibility = () => {
      if (document.visibilityState !== 'visible') return;
      const id = session.activeSession()?.id;
      if (id) void refresh(id);
    };
    document.addEventListener('visibilitychange', onVisibility);
    const onDocClick = (ev: MouseEvent) => {
      if (!open() || !rootRef) return;
      if (!rootRef.contains(ev.target as Node)) setOpen(false);
    };
    document.addEventListener('mousedown', onDocClick);
    onCleanup(() => {
      clearInterval(timer);
      document.removeEventListener('visibilitychange', onVisibility);
      document.removeEventListener('mousedown', onDocClick);
    });
  });

  const items = () => snapshot()?.items ?? [];
  const count = () => items().length;
  const progress = () => snapshot()?.progress?.trim() ?? '';
  const hasContent = () => count() > 0 || progress() !== '';

  return (
    <div ref={rootRef} class={`relative z-[110] shrink-0 ${props.compact ? '' : ''}`}>
      <button
        type="button"
        onClick={() => setOpen((v) => !v)}
        class={`h-7 flex items-center gap-1 px-2 rounded-md border transition select-none
          ${hasContent()
            ? 'border-[color:var(--accent)]/40 text-[color:var(--accent)] bg-[color:var(--accent-soft)]'
            : 'border-[color:var(--border-subtle)] text-zinc-500 bg-[color:var(--bg-elevated)] hover:text-zinc-300'
          } ${props.compact ? 'text-[10px]' : 'text-[11px]'}`}
        title="任务清单（TODO / 待办）"
        aria-label="任务清单"
      >
        <svg class="w-3 h-3 shrink-0" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="1.8">
          <path stroke-linecap="round" stroke-linejoin="round" d="M9 5H7a2 2 0 00-2 2v12a2 2 0 002 2h10a2 2 0 002-2V7a2 2 0 00-2-2h-2M9 5a2 2 0 002 2h2a2 2 0 002-2M9 5a2 2 0 012-2h2a2 2 0 012 2m-6 9l2 2 4-4" />
        </svg>
        <span class="font-medium tabular-nums">{count()}</span>
        <Show when={progress() !== ''}>
          <span class="w-1.5 h-1.5 rounded-full bg-[color:var(--accent)]" />
        </Show>
      </button>

      <Show when={open()}>
        <div class="absolute right-0 top-full mt-2 w-[min(22rem,calc(100vw-2rem))] max-h-[60vh] overflow-y-auto rounded-lg border border-[color:var(--border-subtle)] bg-[color:var(--bg-elevated)] shadow-lg p-3 space-y-2">
          <div class="flex items-center justify-between text-[11px] text-zinc-500">
            <span class="font-semibold uppercase tracking-wider">任务清单</span>
            <span>{count()} 项未完成</span>
          </div>

          <Show when={progress() !== ''}>
            <div class="rounded-md border border-[color:var(--border-subtle)] bg-[color:var(--bg-base)] p-2">
              <div class="text-[10px] uppercase tracking-wider text-zinc-500 mb-1">当前进度</div>
              <div class="text-[11px] text-zinc-300 whitespace-pre-wrap break-words">{progress()}</div>
            </div>
          </Show>

          <Show when={count() > 0} fallback={
            <div class="text-[11px] text-zinc-500 py-2">
              暂无待办事项。多步任务时模型会先记录 TODO 清单，这里就能看到它卡在哪一步。
            </div>
          }>
            <ul class="space-y-1.5">
              <For each={items()}>
                {(it) => (
                  <li class="flex items-start gap-2">
                    <span class={`mt-[1px] shrink-0 px-1.5 py-0.5 rounded border text-[10px] font-medium ${kindMeta(it.kind).cls}`}>
                      {kindMeta(it.kind).label}
                    </span>
                    <div class="min-w-0">
                      <div class="text-[11px] text-zinc-200 break-words leading-snug">{it.content}</div>
                      <Show when={it.sessionTitle && it.sessionId !== snapshot()?.sessionId}>
                        <div class="text-[10px] text-zinc-500 truncate">来源会话：{it.sessionTitle}</div>
                      </Show>
                    </div>
                  </li>
                )}
              </For>
            </ul>
          </Show>

          <div class="pt-1 border-t border-[color:var(--border-subtle)] text-[10px] text-zinc-500">
            清单来自本项目的未完成事项，与模型上下文中的一致
          </div>
        </div>
      </Show>
    </div>
  );
}
