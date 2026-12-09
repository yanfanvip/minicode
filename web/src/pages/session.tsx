import { useParams, useNavigate, useLocation } from '@solidjs/router';
import { useSession } from '../context/session';
import { useServer } from '../context/server';
import { createEffect, createSignal, on, onCleanup, onMount, Show } from 'solid-js';
import { Portal } from 'solid-js/web';
import MessageList from '../components/message-list';
import PromptInput from '../components/prompt-input';
import SessionSidebar from '../components/session-sidebar';
import PromptHistorySidebar from '../components/prompt-history-sidebar';
import FileExplorerPanel from '../components/file-explorer-panel';
import FilePreviewPanel from '../components/file-preview-panel';
import MobileHeader from '../components/mobile-header';
import NotificationBell from '../components/notification-bell';
import TokenPill from '../components/token-pill';
import TodoPill from '../components/todo-pill';
import { useFileExplorer } from '../context/file-explorer';
import { getProviderPricing } from '../api/client';
import { stripWebRoot } from '../lib/webroot';

function getModelLabel(model: string | undefined): string {
  if (!model) return '';
  const parts = model.split('/');
  const name = parts[parts.length - 1];
  return name.replace(/-\d{4}-\d{2}-\d{2}$/, '').replace(/-preview$/, '');
}

function estimateCost(tokens: number, model: string, dynamicPrices: Record<string, number>, models: { id: string; inputPricePerM: number }[]): string | null {
  // Dynamic prices (from real-time API) take precedence for OpenRouter.
  const base = model.split('/').pop() ?? model;
  const dynPrice = dynamicPrices[model] ?? dynamicPrices[base];
  if (dynPrice) {
    const cost = (tokens / 1_000_000) * dynPrice;
    if (cost < 0.0001) return null;
    return cost < 0.01 ? `$${cost.toFixed(4)}` : `$${cost.toFixed(3)}`;
  }
  // Fallback to catalog prices from the model list.
  const info = models.find((m) => m.id === model) ?? models.find((m) => m.id === base);
  if (info && info.inputPricePerM > 0) {
    const cost = (tokens / 1_000_000) * info.inputPricePerM;
    if (cost < 0.0001) return null;
    return cost < 0.01 ? `$${cost.toFixed(4)}` : `$${cost.toFixed(3)}`;
  }
  return null;
}

function shortenPath(path: string): string {
  if (!path) return '';
  const home = path.match(/^\/(Users|home)\/[^/]+/);
  const collapsed = home ? path.replace(home[0], '~') : path;
  const segments = collapsed.split('/').filter(Boolean);
  if (segments.length <= 3) return collapsed;
  return `${collapsed.startsWith('~') ? '~' : ''}/…/${segments.slice(-2).join('/')}`;
}

// MobileMoreMenu keeps the phone header usable: the session header only carries
// the things you glance at (TODO pill, token pill, notifications) and the rest
// (settings / file browser / prompt history) folds into an overflow menu instead
// of crowding the title out of the bar.
function MobileMoreMenu(props: {
  filesOpen: boolean;
  onSettings: () => void;
  onToggleFiles: () => void;
  onHistory: () => void;
}) {
  const [open, setOpen] = createSignal(false);
  const [panelStyle, setPanelStyle] = createSignal<Record<string, string>>({});
  let btnRef: HTMLButtonElement | undefined;

  const updatePanelPosition = () => {
    const el = btnRef;
    if (!el) return;
    const rect = el.getBoundingClientRect();
    const margin = 8;
    const width = 168;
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

  const pick = (fn: () => void) => {
    setOpen(false);
    fn();
  };

  onMount(() => {
    const onViewportChange = () => {
      if (open()) updatePanelPosition();
    };
    window.addEventListener('resize', onViewportChange);
    const onKeyDown = (ev: KeyboardEvent) => {
      if (ev.key === 'Escape') setOpen(false);
    };
    document.addEventListener('keydown', onKeyDown);
    onCleanup(() => {
      window.removeEventListener('resize', onViewportChange);
      document.removeEventListener('keydown', onKeyDown);
    });
  });

  const itemCls = 'w-full flex items-center gap-2 px-2.5 py-2 text-[12px] text-zinc-300 hover:bg-[color:var(--bg-hover)] transition text-left';

  return (
    <div class="relative shrink-0">
      <button
        ref={btnRef}
        type="button"
        onClick={toggle}
        class={`w-9 h-9 flex items-center justify-center rounded-lg transition relative
          ${props.filesOpen || open()
            ? 'text-[color:var(--accent)] bg-[color:var(--accent-soft)]'
            : 'text-zinc-400 hover:text-zinc-100 hover:bg-[color:var(--bg-hover)]'
          }`}
        title="更多"
        aria-label="更多"
        aria-expanded={open()}
      >
        <svg class="w-4 h-4" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2">
          <path stroke-linecap="round" stroke-linejoin="round" d="M12 5h.01M12 12h.01M12 19h.01" />
        </svg>
        <Show when={props.filesOpen}>
          <span class="absolute top-1 right-1 w-1.5 h-1.5 rounded-full bg-[color:var(--accent)]" />
        </Show>
      </button>

      <Show when={open()}>
        <Portal>
          <div class="fixed inset-0 z-[140]" onClick={() => setOpen(false)} aria-hidden="true" />
          <div
            class="fixed z-[150] py-1 rounded-lg border border-[color:var(--border-default)] bg-[color:var(--bg-elevated)] shadow-xl overflow-hidden"
            style={panelStyle()}
            role="menu"
            aria-label="更多操作"
          >
            <button type="button" class={itemCls} onClick={() => pick(props.onSettings)}>
              <svg class="w-4 h-4 shrink-0 text-zinc-500" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="1.8">
                <path stroke-linecap="round" stroke-linejoin="round" d="M10.325 4.317c.426-1.756 2.924-1.756 3.35 0a1.724 1.724 0 002.573 1.066c1.543-.94 3.31.826 2.37 2.37a1.724 1.724 0 001.065 2.572c1.756.426 1.756 2.924 0 3.35a1.724 1.724 0 00-1.066 2.573c.94 1.543-.826 3.31-2.37 2.37a1.724 1.724 0 00-2.572 1.065c-.426 1.756-2.924 1.756-3.35 0a1.724 1.724 0 00-2.573-1.066c-1.543.94-3.31-.826-2.37-2.37a1.724 1.724 0 00-1.065-2.572c-1.756-.426-1.756-2.924 0-3.35a1.724 1.724 0 001.066-2.573c-.94-1.543.826-3.31 2.37-2.37.996.608 2.296.07 2.572-1.065z" />
                <path stroke-linecap="round" stroke-linejoin="round" d="M15 12a3 3 0 11-6 0 3 3 0 016 0z" />
              </svg>
              设置
            </button>
            <button type="button" class={itemCls} onClick={() => pick(props.onToggleFiles)}>
              <svg class={`w-4 h-4 shrink-0 ${props.filesOpen ? 'text-[color:var(--accent)]' : 'text-zinc-500'}`} fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="1.8">
                <path stroke-linecap="round" stroke-linejoin="round" d="M3 7a2 2 0 012-2h4l2 2h8a2 2 0 012 2v8a2 2 0 01-2 2H5a2 2 0 01-2-2V7z" />
              </svg>
              <span class={props.filesOpen ? 'text-[color:var(--accent)]' : ''}>文件浏览</span>
            </button>
            <button type="button" class={itemCls} onClick={() => pick(props.onHistory)}>
              <svg class="w-4 h-4 shrink-0 text-zinc-500" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="1.8">
                <path stroke-linecap="round" stroke-linejoin="round" d="M12 8v4l3 3m6-3a9 9 0 11-18 0 9 9 0 0118 0z" />
              </svg>
              指令历史
            </button>
          </div>
        </Portal>
      </Show>
    </div>
  );
}

export default function Chat() {
  return <ChatContent />;
}

function ChatContent() {
  const session = useSession();
  const server = useServer();
  const explorer = useFileExplorer();
  const params = useParams();
  const navigate = useNavigate();
  const location = useLocation();
  const [historyOpen, setHistoryOpen] = createSignal(false);
  const [filesOpen, setFilesOpen] = createSignal(false);

  // Real-time pricing for OpenRouter.
  const [dynamicPrices, setDynamicPrices] = createSignal<Record<string, number>>({});

  createEffect(on(
    () => {
      const model = session.activeSession()?.model;
      const info = model ? session.models().find(m => m.id === model) : undefined;
      return info?.providerId ?? '';
    },
    (provider) => {
      if (provider === 'openrouter') {
        getProviderPricing(provider)
          .then(setDynamicPrices)
          .catch(() => {});
      }
    }
  ));

  createEffect(on(() => params.id, (id) => {
    if (id) {
      session.selectSession(id);
    }
  }));

  return (
    <div class="app-page">
      <SessionSidebar />
      <div class="flex flex-1 min-w-0 min-h-0">
      <div class="app-main bg-[color:var(--bg-base)] relative flex-1 min-w-0">
        <MobileHeader
          title={session.activeSession()?.title || '新会话'}
          trailing={
            <div class="flex items-center gap-0.5">
              <TodoPill compact />
              <TokenPill />
              <NotificationBell />
              <MobileMoreMenu
                filesOpen={filesOpen()}
                onSettings={() => navigate('/settings', { state: { from: stripWebRoot(location.pathname) } })}
                onToggleFiles={() => setFilesOpen((v) => !v)}
                onHistory={() => setHistoryOpen(true)}
              />
            </div>
          }
        />
        {/* Header */}
        <header
          class="app-header hidden md:grid h-12 border-b border-[color:var(--border-subtle)] items-center px-4 backdrop-blur-sm overflow-visible"
          style={{
            background: 'linear-gradient(var(--tint), var(--tint)) rgba(17,17,20,0.8)',
            'grid-template-columns': 'minmax(0, 1fr) auto auto',
          }}
        >
          <div class="flex items-center gap-2 min-w-0 overflow-hidden">
            <svg class="w-4 h-4 text-zinc-500 shrink-0" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="1.8">
              <path stroke-linecap="round" stroke-linejoin="round" d="M8 10h.01M12 10h.01M16 10h.01M9 16H5a2 2 0 01-2-2V6a2 2 0 012-2h14a2 2 0 012 2v8a2 2 0 01-2 2h-5l-5 5v-5z" />
            </svg>
            <h2 class="text-[13px] font-medium text-zinc-100 truncate">
              {session.activeSession()?.title || '新会话'}
            </h2>
            <Show when={session.loading() || session.hasRunningTools()}>
              <span class="flex items-center gap-1 text-[11px] text-[color:var(--accent)] ml-1 shrink-0">
                <span class="w-1.5 h-1.5 rounded-full bg-[color:var(--accent)] animate-pulse" />
                {session.hasRunningTools() ? '运行工具中' : '生成中'}
              </span>
            </Show>
          </div>

          <div class="flex items-center gap-2 min-w-0 overflow-visible justify-end px-2">
            <Show when={server.directory()}>
              <span
                title={server.directory()}
                class="hidden lg:flex items-center gap-1.5 text-[11px] text-zinc-500 px-2 py-1 rounded-md border border-[color:var(--border-subtle)] bg-[color:var(--bg-elevated)] font-mono max-w-[200px] truncate"
              >
                <svg class="w-3 h-3 shrink-0" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="1.8">
                  <path stroke-linecap="round" stroke-linejoin="round" d="M3 7a2 2 0 012-2h4l2 2h8a2 2 0 012 2v8a2 2 0 01-2 2H5a2 2 0 01-2-2V7z" />
                </svg>
                {shortenPath(server.directory())}
              </span>
            </Show>
            <Show when={session.activeSession()?.model}>
              <span class="hidden xl:inline text-[11px] text-zinc-400 bg-[color:var(--bg-elevated)] px-2 py-1 rounded-md border border-[color:var(--border-subtle)] font-medium">
                {getModelLabel(session.activeSession()?.model)}
              </span>
            </Show>
            <TodoPill />
            <TokenPill />
          </div>

          <div class="flex items-center gap-0.5 shrink-0 border-l border-[color:var(--border-subtle)] pl-2">
            <button
              type="button"
              onClick={() => navigate('/settings', { state: { from: stripWebRoot(location.pathname) } })}
              class="w-7 h-7 flex items-center justify-center rounded-md text-zinc-500 hover:text-zinc-200 hover:bg-[color:var(--bg-hover)] transition"
              title="设置"
              aria-label="设置"
            >
              <svg class="w-4 h-4" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="1.8">
                <path stroke-linecap="round" stroke-linejoin="round" d="M9.594 3.94c.09-.542.56-.94 1.11-.94h2.593c.55 0 1.02.398 1.11.94l.213 1.281c.063.374.313.686.645.87.074.04.147.083.22.127.325.196.72.257 1.075.124l1.217-.456a1.125 1.125 0 011.37.49l1.296 2.247a1.125 1.125 0 01-.26 1.431l-1.003.827c-.293.241-.438.613-.43.992a7.723 7.723 0 010 .255c-.008.378.137.75.43.991l1.004.827c.424.35.534.955.26 1.43l-1.298 2.247a1.125 1.125 0 01-1.369.491l-1.217-.456c-.355-.133-.75-.072-1.076.124a6.47 6.47 0 01-.22.128c-.331.183-.581.495-.644.869l-.213 1.281c-.09.543-.56.941-1.11.941h-2.594c-.55 0-1.019-.398-1.11-.94l-.213-1.281c-.062-.374-.312-.686-.644-.87a6.52 6.52 0 01-.22-.127c-.325-.196-.72-.257-1.076-.124l-1.217.456a1.125 1.125 0 01-1.369-.49l-1.297-2.247a1.125 1.125 0 01.26-1.431l1.004-.827c.292-.24.437-.613.43-.991a6.932 6.932 0 010-.255c-.007-.38.138-.751.43-.992l1.004-.827a1.125 1.125 0 00.26-1.43l-1.298-2.247a1.125 1.125 0 00-1.37-.491l-1.216.456c-.356.133-.751.072-1.076-.124a6.47 6.47 0 01-.22-.128c-.331-.183-.581-.495-.644-.869l-.214-1.281z" />
                <path stroke-linecap="round" stroke-linejoin="round" d="M15 12a3 3 0 11-6 0 3 3 0 016 0z" />
              </svg>
            </button>
            <button
              type="button"
              onClick={() => setFilesOpen((v) => !v)}
              class={`w-7 h-7 flex items-center justify-center rounded-md transition
                ${filesOpen()
                  ? 'text-[color:var(--accent)] bg-[color:var(--accent-soft)]'
                  : 'text-zinc-500 hover:text-zinc-200 hover:bg-[color:var(--bg-hover)]'
                }`}
              title="文件浏览"
              aria-label="文件浏览"
            >
              <svg class="w-4 h-4" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="1.8">
                <path stroke-linecap="round" stroke-linejoin="round" d="M3 7a2 2 0 012-2h4l2 2h8a2 2 0 012 2v8a2 2 0 01-2 2H5a2 2 0 01-2-2V7z" />
              </svg>
            </button>
            <button
              type="button"
              onClick={() => setHistoryOpen(true)}
              class="w-7 h-7 flex items-center justify-center rounded-md text-zinc-500 hover:text-zinc-200 hover:bg-[color:var(--bg-hover)] transition"
              title="指令历史"
              aria-label="指令历史"
            >
              <svg class="w-4 h-4" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="1.8">
                <path stroke-linecap="round" stroke-linejoin="round" d="M12 8v4l3 3m6-3a9 9 0 11-18 0 9 9 0 0118 0z" />
              </svg>
            </button>
            <NotificationBell />
          </div>
        </header>

        {/* Auto-compact notice */}
        <Show when={session.compacted()}>
          <div class="shrink-0 flex items-center gap-2 px-4 py-1.5 text-[12px] text-amber-300 bg-amber-400/10 border-b border-amber-400/20">
            <svg class="w-3.5 h-3.5 shrink-0" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2">
              <path stroke-linecap="round" stroke-linejoin="round" d="M13 16h-1v-4h-1m1-4h.01M21 12a9 9 0 11-18 0 9 9 0 0118 0z" />
            </svg>
            上下文已自动压缩 — 对话历史已裁剪以适应模型上下文窗口。
          </div>
        </Show>

        {/* Thinking-overflow retry hint */}
        <Show when={session.thinkingRetry()}>
          {(info) => {
            const modeLabel = () => {
              const m = info().reasoningMode;
              if (m === 'none') return '关闭';
              if (m === 'low') return '低';
              if (m === 'medium') return '中';
              if (m === 'high') return '高';
              return m;
            };
            return (
              <div class="shrink-0 flex items-center gap-2 px-4 py-1.5 text-[12px] text-blue-300 bg-blue-400/10 border-b border-blue-400/20">
                <svg class="w-3.5 h-3.5 shrink-0 animate-spin" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2">
                  <path stroke-linecap="round" stroke-linejoin="round" d="M4 4v5h.582m15.356 2A8.001 8.001 0 004.582 9m0 0H9m11 11v-5h-.581m0 0a8.003 8.003 0 01-15.357-2m15.357 2H15" />
                </svg>
                {info().kind === 'truncated'
                  ? <>回复输出被截断，已放大输出预算{info().maxTokens ? `至 ${info().maxTokens} tokens` : ''}，正在进行第 {info().attempt} 次重试（退避 {info().backoffSeconds}秒）…</>
                  : <>思考内容过长，正在进行第 {info().attempt} 次重试（推理模式: {modeLabel()}，退避 {info().backoffSeconds}秒）…</>}
              </div>
            );
          }}
        </Show>

        {/* Messages */}
        <MessageList />

        <PromptHistorySidebar
          open={historyOpen}
          onClose={() => setHistoryOpen(false)}
          sessionId={() => session.activeSession()?.id}
        />

        {/* Input */}
        <PromptInput />
      </div>

      <FileExplorerPanel
        open={filesOpen}
        onClose={() => {
          setFilesOpen(false);
          explorer.closePreviewPanel();
        }}
      />
      <FilePreviewPanel
        open={() => filesOpen() && explorer.previewPanelOpen() && !!explorer.selectedPath()}
        onClose={() => explorer.closePreviewPanel()}
      />
      </div>
    </div>
  );
}
