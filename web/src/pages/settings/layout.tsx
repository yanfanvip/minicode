import { useNavigate, useLocation, type RouteSectionProps } from '@solidjs/router';
import { For, Show } from 'solid-js';
import { useServer } from '../../context/server';
import { stripWebRoot } from '../../lib/webroot';

// Module-level store so previous route survives SettingsShell remounts.
let storedPreviousRoute = '/plan';

interface NavItem {
  id: string;
  label: string;
  href: string;
  match: (pathname: string) => boolean;
  icon: string;
}

const NAV: NavItem[] = [
  {
    id: 'general',
    label: '常规',
    href: '/settings',
    match: (p) => p === '/settings' || p === '/settings/',
    icon: 'M10.325 4.317c.426-1.756 2.924-1.756 3.35 0a1.724 1.724 0 002.573 1.066c1.543-.94 3.31.826 2.37 2.37a1.724 1.724 0 001.065 2.572c1.756.426 1.756 2.924 0 3.35a1.724 1.724 0 00-1.066 2.573c.94 1.543-.826 3.31-2.37 2.37a1.724 1.724 0 00-2.572 1.065c-.426 1.756-2.924 1.756-3.35 0a1.724 1.724 0 00-2.573-1.066c-1.543.94-3.31-.826-2.37-2.37a1.724 1.724 0 00-1.065-2.572c-1.756-.426-1.756-2.924 0-3.35a1.724 1.724 0 001.066-2.573c-.94-1.543.826-3.31 2.37-2.37.996.608 2.296.07 2.572-1.065zM15 12a3 3 0 11-6 0 3 3 0 016 0z',
  },
  {
    id: 'models',
    label: '模型',
    href: '/settings/models',
    match: (p) => p.startsWith('/settings/models'),
    icon: 'M9.813 15.904L9 18.75l-.813-2.846a4.5 4.5 0 00-3.09-3.09L2.25 12l2.846-.813a4.5 4.5 0 003.09-3.09L9 5.25l.813 2.846a4.5 4.5 0 003.09 3.09L15.75 12l-2.847.813a4.5 4.5 0 00-3.09 3.091z',
  },
  {
    id: 'mcp',
    label: 'MCP',
    href: '/settings/mcp',
    match: (p) => p.startsWith('/settings/mcp'),
    icon: 'M13.19 8.688a4.5 4.5 0 011.242 7.244l-4.5 4.5a4.5 4.5 0 01-6.364-6.364l1.757-1.757m13.35-.622l1.757-1.757a4.5 4.5 0 00-6.364-6.364l-4.5 4.5a4.5 4.5 0 001.242 7.244',
  },
  {
    id: 'skills',
    label: '技能',
    href: '/settings/skills',
    match: (p) => p.startsWith('/settings/skills'),
    icon: 'M3.75 6A2.25 2.25 0 016 3.75h2.25A2.25 2.25 0 0110.5 6v2.25a2.25 2.25 0 01-2.25 2.25H6a2.25 2.25 0 01-2.25-2.25V6zM3.75 15.75A2.25 2.25 0 016 13.5h2.25a2.25 2.25 0 012.25 2.25V18a2.25 2.25 0 01-2.25 2.25H6A2.25 2.25 0 013.75 18v-2.25zM13.5 6a2.25 2.25 0 012.25-2.25H18A2.25 2.25 0 0120.25 6v2.25A2.25 2.25 0 0118 10.5h-2.25a2.25 2.25 0 01-2.25-2.25V6zM13.5 15.75a2.25 2.25 0 012.25-2.25H18a2.25 2.25 0 012.25 2.25V18A2.25 2.25 0 0118 20.25h-2.25A2.25 2.25 0 0113.5 18v-2.25z',
  },
  {
    id: 'about',
    label: '关于',
    href: '/settings/about',
    match: (p) => p.startsWith('/settings/about'),
    icon: 'M11.25 11.25l.041-.02a.75.75 0 011.063.852l-.708 2.836a.75.75 0 001.063.853l.041-.021M21 12a9 9 0 11-18 0 9 9 0 0118 0zm-9-3.75h.008v.008H12V8.25z',
  },
];

export default function SettingsLayout(props: RouteSectionProps) {
  return <SettingsShell>{props.children}</SettingsShell>;
}

function SettingsShell(props: { children?: any }) {
  const navigate = useNavigate();
  const location = useLocation();
  const server = useServer();

  const from = (location.state as Record<string, unknown> | null)?.from;
  if (typeof from === 'string' && !stripWebRoot(from).startsWith('/settings')) {
    storedPreviousRoute = stripWebRoot(from);
  }

  const goBack = () => navigate(stripWebRoot(storedPreviousRoute));

  return (
    <div class="app-page flex-col">
      {/* Mobile header + horizontal tabs */}
      <div class="app-header md:hidden shrink-0 border-b border-[color:var(--border-subtle)] bg-[color:var(--bg-surface)] safe-top">
        <div class="h-12 px-3 flex items-center gap-2">
          <button
            type="button"
            onClick={goBack}
            title="返回"
            class="w-10 h-10 -ml-1 rounded-lg text-zinc-400 hover:text-zinc-100 hover:bg-[color:var(--bg-hover)] flex items-center justify-center transition shrink-0"
          >
            <svg class="w-5 h-5" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2">
              <path stroke-linecap="round" stroke-linejoin="round" d="M15 19l-7-7 7-7" />
            </svg>
          </button>
          <span class="text-[14px] font-semibold text-zinc-100">设置</span>
          <span class={`ml-auto w-1.5 h-1.5 rounded-full shrink-0 ${server.connected() ? 'bg-emerald-400' : 'bg-zinc-600'}`} />
        </div>
        <nav class="flex gap-1.5 px-3 pb-3 overflow-x-auto hide-scrollbar">
          <For each={NAV}>
            {(item) => {
              const active = () => item.match(stripWebRoot(location.pathname));
              return (
                <button
                  type="button"
                  onClick={() => navigate(item.href)}
                  class={`shrink-0 h-8 px-3 rounded-full text-[12px] font-medium transition
                    ${active()
                      ? 'bg-[color:var(--accent-soft)] text-[color:var(--accent)]'
                      : 'text-zinc-400 bg-[color:var(--bg-elevated)] hover:text-zinc-200'
                    }`}
                >
                  {item.label}
                </button>
              );
            }}
          </For>
        </nav>
      </div>

      <div class="flex flex-1 min-h-0">
        <aside
          class="hidden md:flex w-[260px] shrink-0 border-r border-[color:var(--border-subtle)] flex-col"
          style={{ background: 'linear-gradient(var(--tint), var(--tint)) var(--bg-surface)' }}
        >
          <div class="h-12 shrink-0 px-3 flex items-center gap-2">
            <button
              type="button"
              onClick={goBack}
              title="返回"
              class="w-7 h-7 rounded-md text-zinc-400 hover:text-zinc-100 hover:bg-[color:var(--bg-hover)] flex items-center justify-center transition shrink-0"
            >
              <svg class="w-4 h-4" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2">
                <path stroke-linecap="round" stroke-linejoin="round" d="M15 19l-7-7 7-7" />
              </svg>
            </button>
            <span class="text-[13px] font-semibold text-zinc-100">设置</span>
          </div>

          <nav class="flex-1 px-2 pt-1 space-y-0.5 overflow-y-auto">
            <For each={NAV}>
              {(item) => {
                const active = () => item.match(stripWebRoot(location.pathname));
                return (
                  <button
                    type="button"
                    onClick={() => navigate(item.href)}
                    class={`relative w-full flex items-center gap-2.5 px-2.5 py-1.5 rounded-md text-left transition
                      ${active()
                        ? 'bg-[color:var(--bg-hover)] text-zinc-50'
                        : 'text-zinc-400 hover:text-zinc-100 hover:bg-[color:var(--bg-hover)]/50'
                      }`}
                  >
                    <Show when={active()}>
                      <span class="absolute left-0 top-1.5 bottom-1.5 w-[2px] rounded-r bg-[color:var(--accent)]" />
                    </Show>
                    <svg class="w-4 h-4 shrink-0" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="1.8">
                      <path stroke-linecap="round" stroke-linejoin="round" d={item.icon} />
                    </svg>
                    <span class="text-[13px] font-medium">{item.label}</span>
                  </button>
                );
              }}
            </For>
          </nav>

          <div class="border-t border-[color:var(--border-subtle)] h-10 px-3 flex items-center gap-2">
            <span class={`w-1.5 h-1.5 rounded-full shrink-0 ${server.connected() ? 'bg-emerald-400' : 'bg-zinc-600'}`} />
            <span class="text-[11px] text-zinc-500 truncate">
              {server.connected() ? '已连接' : '离线'}
            </span>
          </div>
        </aside>

        <main class="flex-1 min-w-0 app-scroll-y bg-[color:var(--bg-base)]">
          {props.children}
        </main>
      </div>
    </div>
  );
}
