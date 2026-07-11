import { For, Show, createSignal, createEffect, on } from 'solid-js';
import { getUserPrompts, type UserPrompt } from '../api/client';
import { useSession } from '../context/session';

function formatTime(ts: number): string {
  const d = new Date(ts);
  return d.toLocaleString(undefined, {
    month: 'short',
    day: 'numeric',
    hour: '2-digit',
    minute: '2-digit',
  });
}

function truncate(text: string, max = 120): string {
  const oneLine = text.replace(/\s+/g, ' ').trim();
  if (oneLine.length <= max) return oneLine;
  return oneLine.slice(0, max - 1) + '…';
}

interface PromptHistorySidebarProps {
  open: () => boolean;
  onClose: () => void;
  sessionId: () => string | undefined;
}

export default function PromptHistorySidebar(props: PromptHistorySidebarProps) {
  const session = useSession();
  const [prompts, setPrompts] = createSignal<UserPrompt[]>([]);
  const [loading, setLoading] = createSignal(false);

  // Fetch prompts from the database when the sidebar opens or session changes.
  createEffect(on(
    [props.open, props.sessionId],
    ([isOpen, sid]) => {
      if (!isOpen || !sid) return;
      setLoading(true);
      getUserPrompts(sid)
        .then((data) => setPrompts(data || []))
        .catch(() => setPrompts([]))
        .finally(() => setLoading(false));
    },
  ));

  const handleSelect = async (messageId: string) => {
    const ok = await session.locateMessage(messageId);
    if (!ok) console.warn('failed to locate message', messageId);
    props.onClose();
  };

  return (
    <Show when={props.open()}>
      {/* Backdrop */}
      <div
        class="fixed inset-0 z-[200] bg-black/40 backdrop-blur-[1px]"
        onClick={props.onClose}
      />

      {/* Panel */}
      <aside
        class="fixed top-0 right-0 z-[201] h-full w-full max-w-sm flex flex-col
               border-l border-[color:var(--border-subtle)] bg-[color:var(--bg-surface)]
               shadow-2xl animate-slide-in-right"
        role="dialog"
        aria-label="指令历史"
      >
        <header class="shrink-0 flex items-center justify-between px-4 h-12 border-b border-[color:var(--border-subtle)]">
          <div class="flex items-center gap-2">
            <svg class="w-4 h-4 text-[color:var(--accent)]" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="1.8">
              <path stroke-linecap="round" stroke-linejoin="round" d="M12 8v4l3 3m6-3a9 9 0 11-18 0 9 9 0 0118 0z" />
            </svg>
            <h3 class="text-[13px] font-semibold text-zinc-100">History</h3>
            <span class="text-[11px] text-zinc-500">{prompts().length} 条</span>
          </div>
          <button
            type="button"
            onClick={props.onClose}
            class="w-7 h-7 flex items-center justify-center rounded-md text-zinc-500 hover:text-zinc-200 hover:bg-[color:var(--bg-hover)] transition"
            title="关闭"
          >
            <svg class="w-4 h-4" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2">
              <path stroke-linecap="round" stroke-linejoin="round" d="M6 18L18 6M6 6l12 12" />
            </svg>
          </button>
        </header>

        <div class="flex-1 overflow-y-auto">
          <Show when={!loading() && prompts().length > 0}>
            <ul class="py-2">
              <For each={prompts()}>
                {(item, index) => (
                  <li>
                    <button
                      type="button"
                      onClick={() => handleSelect(item.id)}
                      class="w-full text-left px-4 py-3 hover:bg-[color:var(--bg-hover)] transition group border-b border-[color:var(--border-subtle)]/50"
                    >
                      <div class="flex items-center gap-2 mb-1">
                        <span class="text-[10px] font-medium text-[color:var(--accent)] bg-[color:var(--accent-soft)] px-1.5 py-0.5 rounded">
                          #{index() + 1}
                        </span>
                        <span class="text-[10px] text-zinc-600">{formatTime(item.createdAt)}</span>
                      </div>
                      <p class="text-[12px] text-zinc-300 leading-relaxed line-clamp-3 group-hover:text-zinc-100 transition">
                        {truncate(item.text)}
                      </p>
                    </button>
                  </li>
                )}
              </For>
            </ul>
          </Show>

          <Show when={loading()}>
            <div class="flex flex-col items-center justify-center py-16 px-6 text-center">
              <div class="w-5 h-5 border-[1.5px] border-zinc-500 border-t-transparent rounded-full animate-spin mb-3" />
              <p class="text-[12px] text-zinc-500">加载中...</p>
            </div>
          </Show>

          <Show when={!loading() && prompts().length === 0}>
            <div class="flex flex-col items-center justify-center py-16 px-6 text-center">
              <p class="text-[13px] text-zinc-400 mb-1">暂无指令记录</p>
              <p class="text-[12px] text-zinc-600">发送消息后，你的输入会显示在这里。</p>
            </div>
          </Show>
        </div>
      </aside>
    </Show>
  );
}
