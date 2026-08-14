import { createSignal, Show, For, onCleanup } from 'solid-js';
import { Portal } from 'solid-js/web';
import { useNotifications, type Notification } from '../context/notification';
import { useNavigate } from '@solidjs/router';

function formatTime(ts: number): string {
  const diffMin = Math.floor((Date.now() - ts) / 60000);
  if (diffMin < 1) return '刚刚';
  if (diffMin < 60) return `${diffMin}分钟`;
  const diffHr = Math.floor(diffMin / 60);
  if (diffHr < 24) return `${diffHr}小时`;
  return `${Math.floor(diffHr / 24)}天`;
}

function statusIcon(type: Notification['type']) {
  if (type === 'task.completed' || type === 'session.done') {
    return <svg class="w-3 h-3 text-emerald-400" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2.5"><path stroke-linecap="round" stroke-linejoin="round" d="M5 13l4 4L19 7" /></svg>;
  }
  if (type === 'task.failed' || type === 'session.error') {
    return <svg class="w-3 h-3 text-red-400" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2.5"><path stroke-linecap="round" stroke-linejoin="round" d="M6 18L18 6M6 6l12 12" /></svg>;
  }
  return <span class="w-1.5 h-1.5 rounded-full bg-amber-400 animate-pulse inline-block" />;
}

function statusLabel(type: Notification['type']): string {
  switch (type) {
    case 'task.started':
      return '任务已开始';
    case 'task.completed':
      return '任务已完成';
    case 'task.failed':
      return '任务失败';
    case 'session.done':
      return '会话已完成';
    case 'session.error':
      return '会话异常结束';
    default:
      return '';
  }
}

export default function NotificationBell() {
  const notifs = useNotifications();
  const navigate = useNavigate();
  const [open, setOpen] = createSignal(false);
  const [panelStyle, setPanelStyle] = createSignal<Record<string, string>>({});
  let btnRef: HTMLButtonElement | undefined;

  const updatePanelPosition = () => {
    const el = btnRef;
    if (!el) return;
    const rect = el.getBoundingClientRect();
    const margin = 8;
    const width = Math.min(288, window.innerWidth - margin * 2);
    // Right-align panel to the bell; clamp within viewport.
    let right = window.innerWidth - rect.right;
    right = Math.max(margin, Math.min(right, window.innerWidth - width - margin));
    setPanelStyle({
      top: `${Math.round(rect.bottom + 6)}px`,
      right: `${Math.round(right)}px`,
      width: `${width}px`,
    });
  };

  const toggle = (e: MouseEvent) => {
    e.stopPropagation();
    const next = !open();
    if (next) updatePanelPosition();
    setOpen(next);
  };

  const handleClick = (notif: Notification) => {
    notifs.markRead(notif.id);
    setOpen(false);
    if (notif.sessionId) {
      navigate(`/session/${notif.sessionId}`);
      return;
    }
    if (notif.planId) {
      navigate(`/plan/${notif.planId}`);
    }
  };

  // Keep panel anchored while open (orientation / address-bar resize).
  const onViewportChange = () => {
    if (open()) updatePanelPosition();
  };
  if (typeof window !== 'undefined') {
    window.addEventListener('resize', onViewportChange);
    window.addEventListener('scroll', onViewportChange, true);
    onCleanup(() => {
      window.removeEventListener('resize', onViewportChange);
      window.removeEventListener('scroll', onViewportChange, true);
    });
  }

  return (
    <div class="relative flex items-center shrink-0">
      <button
        ref={btnRef}
        type="button"
        onClick={toggle}
        class="w-9 h-9 md:w-7 md:h-7 flex items-center justify-center rounded-lg md:rounded-md text-zinc-400 md:text-zinc-500 hover:text-zinc-100 md:hover:text-zinc-200 hover:bg-[color:var(--bg-hover)] transition relative"
        title="通知"
        aria-label="通知"
        aria-expanded={open()}
      >
        <svg class="w-4 h-4" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="1.8">
          <path stroke-linecap="round" stroke-linejoin="round" d="M15 17h5l-1.405-1.405A2.032 2.032 0 0118 14.158V11a6.002 6.002 0 00-4-5.659V5a2 2 0 10-4 0v.341C7.67 6.165 6 8.388 6 11v3.159c0 .538-.214 1.055-.595 1.436L4 17h5m6 0v1a3 3 0 11-6 0v-1m6 0H9" />
        </svg>
        <Show when={notifs.unreadCount() > 0}>
          <span class="absolute top-1 right-1 md:top-0 md:right-0 md:-top-0.5 md:-right-0.5 min-w-[14px] h-[14px] flex items-center justify-center rounded-full bg-red-500 text-[9px] font-bold text-white px-1 leading-none">
            {notifs.unreadCount() > 9 ? '9+' : notifs.unreadCount()}
          </span>
        </Show>
      </button>

      <Show when={open()}>
        <Portal>
          <div class="fixed inset-0 z-[140]" onClick={() => setOpen(false)} aria-hidden="true" />
          <div
            class="fixed z-[150] bg-[color:var(--bg-elevated)] border border-[color:var(--border-default)] rounded-lg shadow-xl max-h-[min(20rem,70vh)] overflow-hidden flex flex-col"
            style={panelStyle()}
            role="dialog"
            aria-label="通知"
          >
            <div class="flex items-center justify-between px-3 py-2 border-b border-[color:var(--border-subtle)]">
              <span class="text-[11px] font-semibold text-zinc-200">通知</span>
              <Show when={notifs.notifications().length > 0}>
                <button
                  type="button"
                  onClick={() => notifs.clear()}
                  class="text-[10px] text-zinc-500 hover:text-zinc-300 transition"
                >
                  全部清除
                </button>
              </Show>
            </div>
            <div class="overflow-y-auto flex-1">
              <Show
                when={notifs.notifications().length > 0}
                fallback={
                  <div class="px-3 py-6 text-center text-[12px] text-zinc-600">
                    暂无通知
                  </div>
                }
              >
                <For each={notifs.notifications().slice(0, 30)}>
                  {(n) => (
                    <div
                      onClick={() => handleClick(n)}
                      class={`px-3 py-2 border-b border-[color:var(--border-subtle)] last:border-b-0 cursor-pointer hover:bg-[color:var(--bg-hover)] transition flex items-start gap-2 ${!n.read ? 'bg-[color:var(--accent-soft)]/30' : ''}`}
                    >
                      <span class="mt-0.5 shrink-0">{statusIcon(n.type)}</span>
                      <div class="min-w-0 flex-1">
                        <p class="text-[12px] text-zinc-200 truncate">{n.taskTitle}</p>
                        <p class="text-[10px] text-zinc-500 mt-0.5">
                          {statusLabel(n.type)}
                          <span class="ml-1.5">{formatTime(n.timestamp)}</span>
                        </p>
                      </div>
                      <Show when={!n.read}>
                        <span class="w-1.5 h-1.5 rounded-full bg-[color:var(--accent)] shrink-0 mt-1.5" />
                      </Show>
                    </div>
                  )}
                </For>
              </Show>
            </div>
          </div>
        </Portal>
      </Show>
    </div>
  );
}
