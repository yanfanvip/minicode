import { useNavigate, useLocation, type NavigateOptions } from '@solidjs/router';
import { usePlan } from '../context/plan';
import { useServer } from '../context/server';
import type { Plan } from '../api/client';
import { createSignal, createMemo, For, Show } from 'solid-js';
import { useMobileNav } from '../context/mobile-nav';
import { useTerminal } from '../context/terminal';
import { stripWebRoot } from '../lib/webroot';

function formatTime(ts: number): string {
  const d = new Date(ts);
  const now = new Date();
  const diffMs = now.getTime() - d.getTime();
  const diffMin = Math.floor(diffMs / 60000);
  if (diffMin < 1) return '刚刚';
  if (diffMin < 60) return `${diffMin}m`;
  const diffHr = Math.floor(diffMin / 60);
  if (diffHr < 24) return `${diffHr}h`;
  const diffDay = Math.floor(diffHr / 24);
  if (diffDay < 7) return `${diffDay}d`;
  return d.toLocaleDateString(undefined, { month: 'short', day: 'numeric' });
}

function shortenPath(path: string): string {
  if (!path) return '';
  const home = path.match(/^\/(Users|home)\/[^/]+/);
  const collapsed = home ? path.replace(home[0], '~') : path;
  const segments = collapsed.split('/').filter(Boolean);
  if (segments.length <= 2) return collapsed;
  return `${collapsed.startsWith('~') ? '~' : ''}/…/${segments.slice(-2).join('/')}`;
}

export default function PlanSidebar() {
  const plan = usePlan();
  const server = useServer();
  const navigate = useNavigate();
  const location = useLocation();
  const mobile = useMobileNav();
  const terminal = useTerminal();
  const [query, setQuery] = createSignal('');
  const [collapsed, setCollapsed] = createSignal(false);
  const [archiveFilter, setArchiveFilter] = createSignal<'active' | 'archived'>('active');

  const closeIfMobile = () => {
    if (mobile.isMobile()) mobile.closeSidebar();
  };

  const navTo = (path: string, options?: Partial<NavigateOptions>) => {
    navigate(path, options);
    closeIfMobile();
  };

  const showExpanded = () => (mobile.isMobile() ? mobile.sidebarOpen() : !collapsed());
  const showCollapsedRail = () => !mobile.isMobile() && collapsed();

  const handleNew = async () => {
    const p = await plan.newPlan();
    navTo(`/plan/${p.id}`);
  };

  const handleSelect = (id: string) => {
    plan.selectPlan(id);
    navTo(`/plan/${id}`);
  };

  const handleDelete = async (e: MouseEvent, id: string) => {
    e.stopPropagation();
    if (!confirm('确定删除此计划？')) return;
    const wasActive = plan.activePlan()?.id === id;
    const onPlanPage = location.pathname.includes(`/plan/${id}`);
    await plan.deletePlan(id);
    if (wasActive || onPlanPage) {
      navTo('/plan');
    }
  };

  const isArchived = (p: Plan) => p.status === 'locked' && p.allTasksCompleted === true;
  const isActive = (p: Plan) => p.status === 'open' || (p.status === 'locked' && !p.allTasksCompleted);

  const filtered = createMemo(() => {
    const q = query().trim().toLowerCase();
    const mode = archiveFilter();
    let list = plan.plans();
    if (mode === 'active') {
      list = list.filter(isActive);
    } else {
      list = list.filter(isArchived);
    }
    if (!q) return list;
    return list.filter((p) =>
      (p.title || '').toLowerCase().includes(q)
    );
  });

  const archivedCount = createMemo(() => plan.plans().filter(isArchived).length);

  return (
    <>
    <Show when={showCollapsedRail()}>
        <div class="w-12 border-r border-[color:var(--border-subtle)] flex flex-col items-center py-2 gap-1 bg-[color:var(--bg-surface)]">
          <button
            onClick={() => setCollapsed(false)}
            title="展开侧边栏"
            class="w-8 h-8 rounded-lg text-zinc-500 hover:text-zinc-100 hover:bg-[color:var(--bg-hover)] flex items-center justify-center transition"
          >
            <svg class="w-4 h-4" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2">
              <path stroke-linecap="round" stroke-linejoin="round" d="M4 6h16M4 12h16M4 18h16" />
            </svg>
          </button>
          <button
            onClick={handleNew}
            title="新建计划"
            class="w-8 h-8 rounded-lg text-zinc-400 hover:text-zinc-100 hover:bg-[color:var(--bg-hover)] flex items-center justify-center transition"
          >
            <svg class="w-4 h-4" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2">
              <path stroke-linecap="round" stroke-linejoin="round" d="M12 4v16m8-8H4" />
            </svg>
          </button>
          <div class="flex-1" />
          <button
            onClick={() => navTo('/')}
            title="编码"
            class={`w-8 h-8 rounded-lg flex items-center justify-center transition
              ${location.pathname === '/' || location.pathname.startsWith('/session')
                ? 'text-[color:var(--accent)] bg-[color:var(--accent-soft)]'
                : 'text-zinc-500 hover:text-zinc-100 hover:bg-[color:var(--bg-hover)]'
              }`}
          >
            <svg class="w-4 h-4" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2">
              <path stroke-linecap="round" stroke-linejoin="round" d="M13 10V3L4 14h7v7l9-11h-7z" />
            </svg>
          </button>
          <button
            onClick={() => navTo('/plan')}
            title="计划看板"
            class={`w-8 h-8 rounded-lg flex items-center justify-center transition
              ${location.pathname.startsWith('/plan')
                ? 'text-[color:var(--accent)] bg-[color:var(--accent-soft)]'
                : 'text-zinc-500 hover:text-zinc-100 hover:bg-[color:var(--bg-hover)]'
              }`}
          >
            <svg class="w-4 h-4" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="1.8">
              <path stroke-linecap="round" stroke-linejoin="round" d="M9 5H7a2 2 0 00-2 2v12a2 2 0 002 2h10a2 2 0 002-2V7a2 2 0 00-2-2h-2M9 5a2 2 0 002 2h2a2 2 0 002-2M9 5a2 2 0 012-2h2a2 2 0 012 2" />
            </svg>
          </button>
          <button
            onClick={() => navTo('/notes')}
            title="笔记"
            class={`w-8 h-8 rounded-lg flex items-center justify-center transition
              ${location.pathname.startsWith('/notes')
                ? 'text-[color:var(--accent)] bg-[color:var(--accent-soft)]'
                : 'text-zinc-500 hover:text-zinc-100 hover:bg-[color:var(--bg-hover)]'
              }`}
          >
            <svg class="w-4 h-4" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="1.8">
              <path stroke-linecap="round" stroke-linejoin="round" d="M19.5 14.25v-2.625a3.375 3.375 0 00-3.375-3.375h-1.5A1.125 1.125 0 0113.5 7.125v-1.5a3.375 3.375 0 00-3.375-3.375H8.25m0 12.75h7.5m-7.5 3H12M10.5 2.25H5.625c-.621 0-1.125.504-1.125 1.125v17.25c0 .621.504 1.125 1.125 1.125h12.75c.621 0 1.125-.504 1.125-1.125V11.25a9 9 0 00-9-9z" />
            </svg>
          </button>
          <button
            onClick={() => navTo('/callgraph')}
            title="调用图"
            class={`w-8 h-8 rounded-lg flex items-center justify-center transition
              ${location.pathname.startsWith('/callgraph')
                ? 'text-[color:var(--accent)] bg-[color:var(--accent-soft)]'
                : 'text-zinc-500 hover:text-zinc-100 hover:bg-[color:var(--bg-hover)]'
              }`}
          >
            <svg class="w-4 h-4" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="1.8">
              <path stroke-linecap="round" stroke-linejoin="round" d="M13.81 9.06l.28.28a2.69 2.69 0 010 3.81l-5.66 5.66a2.69 2.69 0 01-3.81 0l-.28-.28a2.69 2.69 0 010-3.81l5.66-5.66a2.69 2.69 0 013.81 0zM17.19 9.06l.28.28a2.69 2.69 0 010 3.81l-.28.28" />
            </svg>
          </button>
          <button
            onClick={() => navTo('/docindex')}
            title="文档索引"
            class={`w-8 h-8 rounded-lg flex items-center justify-center transition
              ${location.pathname.startsWith('/docindex')
                ? 'text-[color:var(--accent)] bg-[color:var(--accent-soft)]'
                : 'text-zinc-500 hover:text-zinc-100 hover:bg-[color:var(--bg-hover)]'
              }`}
          >
            <svg class="w-4 h-4" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="1.8">
              <path stroke-linecap="round" stroke-linejoin="round" d="M12 6.042A8.967 8.967 0 006 3.75c-1.052 0-2.062.18-3 .512v14.25A8.987 8.987 0 016 18c2.305 0 4.408.867 6 2.292m0-14.25a8.966 8.966 0 016-2.292c1.052 0 2.062.18 3 .512v14.25A8.987 8.987 0 0018 18a8.967 8.967 0 00-6 2.292m0-14.25v14.25" />
            </svg>
          </button>
          <button
            onClick={() => navTo('/files')}
            title="文件浏览"
            class={`w-8 h-8 rounded-lg flex items-center justify-center transition
              ${location.pathname.startsWith('/files')
                ? 'text-[color:var(--accent)] bg-[color:var(--accent-soft)]'
                : 'text-zinc-500 hover:text-zinc-100 hover:bg-[color:var(--bg-hover)]'
              }`}
          >
            <svg class="w-4 h-4" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="1.8">
              <path stroke-linecap="round" stroke-linejoin="round" d="M3 7a2 2 0 012-2h4l2 2h8a2 2 0 012 2v8a2 2 0 01-2 2H5a2 2 0 01-2-2V7z" />
            </svg>
          </button>
          <button
            onClick={() => navTo('/cache-monitoring')}
            title="缓存监控"
            class={`w-8 h-8 rounded-lg flex items-center justify-center transition
              ${location.pathname.startsWith('/cache-monitoring')
                ? 'text-[color:var(--accent)] bg-[color:var(--accent-soft)]'
                : 'text-zinc-500 hover:text-zinc-100 hover:bg-[color:var(--bg-hover)]'
              }`}
          >
            <svg class="w-4 h-4" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="1.8">
              <path stroke-linecap="round" stroke-linejoin="round" d="M9 19v-6a2 2 0 00-2-2H5a2 2 0 00-2 2v6a2 2 0 002 2h2a2 2 0 002-2zm0 0V9a2 2 0 012-2h2a2 2 0 012 2v10m-6 0a2 2 0 002 2h2a2 2 0 002-2m0 0V5a2 2 0 012-2h2a2 2 0 012 2v14a2 2 0 01-2 2h-2a2 2 0 01-2-2z" />
            </svg>
          </button>
          <button
            onClick={() => { terminal.toggle(); closeIfMobile(); }}
            title="控制台 (Ctrl+`)"
            class={`w-8 h-8 rounded-lg flex items-center justify-center transition relative
              ${terminal.visible()
                ? 'text-[color:var(--accent)] bg-[color:var(--accent-soft)]'
                : 'text-zinc-500 hover:text-zinc-100 hover:bg-[color:var(--bg-hover)]'
              }`}
          >
            <svg class="w-4 h-4" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2">
              <polyline points="4 17 10 11 4 5" />
              <line x1="12" y1="19" x2="20" y2="19" />
            </svg>
            {terminal.connected() && (
              <span title="已连接" class="absolute top-0.5 right-0.5 w-1.5 h-1.5 rounded-full shrink-0 bg-emerald-400"></span>
            )}
          </button>
          <button
            onClick={() => navTo('/settings', { state: { from: stripWebRoot(location.pathname) } })}
            title="设置"
            class="w-8 h-8 rounded-lg text-zinc-500 hover:text-zinc-100 hover:bg-[color:var(--bg-hover)] flex items-center justify-center transition"
          >
            <svg class="w-4 h-4" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="1.8">
              <path stroke-linecap="round" stroke-linejoin="round" d="M10.325 4.317c.426-1.756 2.924-1.756 3.35 0a1.724 1.724 0 002.573 1.066c1.543-.94 3.31.826 2.37 2.37a1.724 1.724 0 001.065 2.572c1.756.426 1.756 2.924 0 3.35a1.724 1.724 0 00-1.066 2.573c.94 1.543-.826 3.31-2.37 2.37a1.724 1.724 0 00-2.572 1.065c-.426 1.756-2.924 1.756-3.35 0a1.724 1.724 0 00-2.573-1.066c-1.543.94-3.31-.826-2.37-2.37a1.724 1.724 0 00-1.065-2.572c-1.756-.426-1.756-2.924 0-3.35a1.724 1.724 0 001.066-2.573c-.94-1.543.826-3.31 2.37-2.37.996.608 2.296.07 2.572-1.065zM15 12a3 3 0 11-6 0 3 3 0 016 0z" />
            </svg>
          </button>
        </div>
    </Show>

    <Show when={showExpanded()}>
      <Show when={mobile.isMobile()}>
        <div
          class="fixed inset-0 z-40 bg-black/60 md:hidden"
          onClick={() => mobile.closeSidebar()}
          aria-hidden="true"
        />
      </Show>
    <div
      class={`flex flex-col max-h-[100dvh] ${
        mobile.isMobile()
          ? 'fixed inset-y-0 left-0 z-50 w-[min(280px,85vw)] shadow-2xl animate-fade-in-left safe-top safe-bottom'
          : 'w-[260px] shrink-0 border-r border-[color:var(--border-subtle)]'
      }`}
      style={{ background: 'linear-gradient(var(--tint), var(--tint)) var(--bg-surface)' }}
    >
      {/* Header: brand + collapse + new */}
      <div class="h-12 shrink-0 px-3 flex items-center gap-2">
        <button
          onClick={() => navTo('/plan')}
          title="计划"
          class="flex items-center gap-2 flex-1 min-w-0 group"
        >
          <span class={`w-6 h-6 rounded-md bg-[color:var(--accent)] flex items-center justify-center shadow-sm ring-1 ring-white/10 shrink-0 ${(plan.hasRunningTasks() || server.hasRunningSessions()) ? 'animate-spin' : ''}`}>
            <svg class="w-3 h-3 text-[color:var(--on-primary)]" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2.6">
              <path stroke-linecap="round" stroke-linejoin="round" d="M9 12h6m-6 4h6m2 5H7a2 2 0 01-2-2V5a2 2 0 012-2h5.586a1 1 0 01.707.293l5.414 5.414a1 1 0 01.293.707V19a2 2 0 01-2 2z" />
            </svg>
          </span>
          <span class="text-[13px] font-semibold text-zinc-100 group-hover:text-white truncate">计划</span>
          <Show when={plan.hasRunningTasks() || server.hasRunningSessions()}>
            <span class="text-[10px] font-medium text-blue-400 shrink-0 animate-pulse">运行中</span>
          </Show>
        </button>
        <button
          onClick={handleNew}
          title="新建计划"
          class="w-7 h-7 rounded-md text-zinc-400 hover:text-zinc-100 hover:bg-[color:var(--bg-hover)] flex items-center justify-center transition"
        >
          <svg class="w-4 h-4" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2">
            <path stroke-linecap="round" stroke-linejoin="round" d="M12 5v14M5 12h14" />
          </svg>
        </button>
        <Show
          when={mobile.isMobile()}
          fallback={
            <button
              onClick={() => setCollapsed(true)}
              title="收起侧边栏"
              class="w-7 h-7 rounded-md text-zinc-500 hover:text-zinc-100 hover:bg-[color:var(--bg-hover)] flex items-center justify-center transition"
            >
              <svg class="w-4 h-4" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2">
                <path stroke-linecap="round" stroke-linejoin="round" d="M11 19l-7-7 7-7m8 14l-7-7 7-7" />
              </svg>
            </button>
          }
        >
          <button
            onClick={() => mobile.closeSidebar()}
            title="关闭菜单"
            class="w-7 h-7 rounded-md text-zinc-500 hover:text-zinc-100 hover:bg-[color:var(--bg-hover)] flex items-center justify-center transition"
          >
            <svg class="w-4 h-4" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2">
              <path stroke-linecap="round" stroke-linejoin="round" d="M6 18L18 6M6 6l12 12" />
            </svg>
          </button>
        </Show>
      </div>

      {/* Search */}
      <div class="px-3 pb-2">
        <div class="relative">
          <svg class="w-3.5 h-3.5 text-zinc-500 absolute left-2.5 top-1/2 -translate-y-1/2 pointer-events-none" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2">
            <path stroke-linecap="round" stroke-linejoin="round" d="M21 21l-4.35-4.35M17 10a7 7 0 11-14 0 7 7 0 0114 0z" />
          </svg>
          <input
            type="text"
            value={query()}
            onInput={(e) => setQuery(e.currentTarget.value)}
            placeholder="搜索计划"
            class="w-full h-8 pl-8 pr-2 bg-[color:var(--bg-base)] border border-transparent
                   rounded-md text-[12px] text-zinc-200 placeholder-zinc-600
                   focus:outline-none focus:border-[color:var(--border-default)] focus:bg-[color:var(--bg-elevated)]
                   transition"
          />
        </div>
      </div>

      {/* Archive filter */}
      <div class="px-3 pb-2">
        <div class="flex rounded-lg border border-[color:var(--border-default)] overflow-hidden">
          <button
            onClick={() => setArchiveFilter('active')}
            class={`flex-1 py-1 text-[11px] font-medium transition ${archiveFilter() === 'active' ? 'bg-[color:var(--accent-soft)] text-[color:var(--accent)]' : 'text-zinc-500 hover:text-zinc-300'}`}
          >
            进行中
          </button>
          <button
            onClick={() => setArchiveFilter('archived')}
            class={`flex-1 py-1 text-[11px] font-medium transition ${archiveFilter() === 'archived' ? 'bg-[color:var(--accent-soft)] text-[color:var(--accent)]' : 'text-zinc-500 hover:text-zinc-300'}`}
          >
            归档
            <Show when={archivedCount() > 0}>
              <span class="ml-1 text-[10px] opacity-60">({archivedCount()})</span>
            </Show>
          </button>
        </div>
      </div>

      {/* Plan list */}
      <div class="flex-1 overflow-y-auto px-2 pt-1 pb-2">
        <For each={filtered()}>
          {(p) => {
            const isActive = () => plan.activePlan()?.id === p.id;
            const statusBadge = () => {
              if (p.status === 'locked') {
                if (p.breakdownStatus === 'in_progress') return { icon: 'pulse', color: 'text-amber-400' };
                if (p.breakdownStatus === 'completed') return { icon: 'check', color: 'text-emerald-400' };
                if (p.breakdownStatus === 'failed') return { icon: 'x', color: 'text-red-400' };
                return { icon: 'lock', color: 'text-amber-400' };
              }
              return { icon: 'dot', color: 'text-zinc-500' };
            };
            return (
              <div
                onClick={() => handleSelect(p.id)}
                class={`group relative cursor-pointer rounded-md px-2.5 py-1.5 text-[13px] transition
                  ${isActive()
                    ? 'bg-[color:var(--accent-soft)] text-[color:var(--accent)]'
                    : 'text-zinc-400 hover:bg-[color:var(--bg-hover)]/50 hover:text-zinc-200'
                  }`}
              >
                <div class="flex items-center gap-2">
                  <Show when={isActive()}>
                    <span class="w-1 h-1 rounded-full bg-[color:var(--accent)] shrink-0" />
                  </Show>
                  <span class="truncate flex-1 min-w-0">{p.title || '未命名计划'}</span>
                  <span class={`shrink-0 ${statusBadge().color}`}>
                    <Show when={statusBadge().icon === 'lock'}>
                      <svg class="w-3 h-3" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2">
                        <path stroke-linecap="round" stroke-linejoin="round" d="M12 15v2m-6 4h12a2 2 0 002-2v-6a2 2 0 00-2-2H6a2 2 0 00-2 2v6a2 2 0 002 2zm10-10V7a4 4 0 00-8 0v4h8z" />
                      </svg>
                    </Show>
                    <Show when={statusBadge().icon === 'pulse'}>
                      <span class="w-1.5 h-1.5 rounded-full bg-amber-400 animate-pulse inline-block" />
                    </Show>
                    <Show when={statusBadge().icon === 'check'}>
                      <svg class="w-3 h-3" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2.5">
                        <path stroke-linecap="round" stroke-linejoin="round" d="M5 13l4 4L19 7" />
                      </svg>
                    </Show>
                    <Show when={statusBadge().icon === 'x'}>
                      <svg class="w-3 h-3" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2.5">
                        <path stroke-linecap="round" stroke-linejoin="round" d="M6 18L18 6M6 6l12 12" />
                      </svg>
                    </Show>
                  </span>
                  <span class={`text-[10.5px] tabular-nums shrink-0 transition ${isActive() ? 'text-zinc-500' : 'text-zinc-600'} group-hover:opacity-0`}>
                    {formatTime(p.updatedAt)}
                  </span>
                  <button
                    onClick={(e) => handleDelete(e, p.id)}
                    title="删除"
                    class="absolute right-1.5 w-6 h-6 rounded
                           opacity-0 group-hover:opacity-100
                           text-zinc-500 hover:text-red-400 hover:bg-red-500/10
                           flex items-center justify-center transition"
                  >
                    <svg class="w-3.5 h-3.5" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2">
                      <path stroke-linecap="round" stroke-linejoin="round" d="M19 7l-.867 12.142A2 2 0 0116.138 21H7.862a2 2 0 01-1.995-1.858L5 7m5 4v6m4-6v6M1 7h22M10 7V4a1 1 0 011-1h2a1 1 0 011 1v3" />
                    </svg>
                  </button>
                </div>
              </div>
            );
          }}
        </For>
        <Show when={filtered().length === 0}>
          <div class="px-3 py-10 text-center text-[12px] text-zinc-600">
            {query() ? '无匹配结果' : archiveFilter() === 'archived' ? '暂无已归档计划' : '暂无进行中的计划'}
          </div>
        </Show>
      </div>

      {/* Nav items — above footer */}
      <div class="shrink-0 px-2 pb-1">
        <button
          type="button"
          onClick={() => navTo('/')}
          class={`w-full flex items-center gap-2 px-2.5 py-1.5 rounded-md text-[13px] transition
            ${location.pathname === '/' || location.pathname.startsWith('/session')
              ? 'bg-[color:var(--accent-soft)] text-[color:var(--accent)]'
              : 'text-zinc-500 hover:text-zinc-200 hover:bg-[color:var(--bg-hover)]/50'
            }`}
        >
          <svg class="w-3.5 h-3.5 shrink-0" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2">
            <path stroke-linecap="round" stroke-linejoin="round" d="M13 10V3L4 14h7v7l9-11h-7z" />
          </svg>
          <span>编码</span>
        </button>
        <button
          type="button"
          onClick={() => navTo('/plan')}
          class={`w-full flex items-center gap-2 px-2.5 py-1.5 rounded-md text-[13px] transition
            ${location.pathname.startsWith('/plan')
              ? 'bg-[color:var(--accent-soft)] text-[color:var(--accent)]'
              : 'text-zinc-500 hover:text-zinc-200 hover:bg-[color:var(--bg-hover)]/50'
            }`}
        >
          <svg class="w-3.5 h-3.5 shrink-0" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="1.8">
            <path stroke-linecap="round" stroke-linejoin="round" d="M9 5H7a2 2 0 00-2 2v12a2 2 0 002 2h10a2 2 0 002-2V7a2 2 0 00-2-2h-2M9 5a2 2 0 002 2h2a2 2 0 002-2M9 5a2 2 0 012-2h2a2 2 0 012 2" />
          </svg>
          <span>计划看板</span>
        </button>
        <button
          type="button"
          onClick={() => navTo('/notes')}
          class={`w-full flex items-center gap-2 px-2.5 py-1.5 rounded-md text-[13px] transition
            ${location.pathname.startsWith('/notes')
              ? 'bg-[color:var(--accent-soft)] text-[color:var(--accent)]'
              : 'text-zinc-500 hover:text-zinc-200 hover:bg-[color:var(--bg-hover)]/50'
            }`}
        >
          <svg class="w-3.5 h-3.5 shrink-0" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="1.8">
            <path stroke-linecap="round" stroke-linejoin="round" d="M19.5 14.25v-2.625a3.375 3.375 0 00-3.375-3.375h-1.5A1.125 1.125 0 0113.5 7.125v-1.5a3.375 3.375 0 00-3.375-3.375H8.25m0 12.75h7.5m-7.5 3H12M10.5 2.25H5.625c-.621 0-1.125.504-1.125 1.125v17.25c0 .621.504 1.125 1.125 1.125h12.75c.621 0 1.125-.504 1.125-1.125V11.25a9 9 0 00-9-9z" />
          </svg>
          <span>笔记</span>
        </button>
        <button
          type="button"
          onClick={() => navTo('/callgraph')}
          class={`w-full flex items-center gap-2 px-2.5 py-1.5 rounded-md text-[13px] transition
            ${location.pathname.startsWith('/callgraph')
              ? 'bg-[color:var(--accent-soft)] text-[color:var(--accent)]'
              : 'text-zinc-500 hover:text-zinc-200 hover:bg-[color:var(--bg-hover)]/50'
            }`}
        >
          <svg class="w-3.5 h-3.5 shrink-0" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="1.8">
            <path stroke-linecap="round" stroke-linejoin="round" d="M13.81 9.06l.28.28a2.69 2.69 0 010 3.81l-5.66 5.66a2.69 2.69 0 01-3.81 0l-.28-.28a2.69 2.69 0 010-3.81l5.66-5.66a2.69 2.69 0 013.81 0zM17.19 9.06l.28.28a2.69 2.69 0 010 3.81l-.28.28" />
          </svg>
          <span>调用图</span>
        </button>
        <button
          type="button"
          onClick={() => navTo('/docindex')}
          class={`w-full flex items-center gap-2 px-2.5 py-1.5 rounded-md text-[13px] transition
            ${location.pathname.startsWith('/docindex')
              ? 'bg-[color:var(--accent-soft)] text-[color:var(--accent)]'
              : 'text-zinc-500 hover:text-zinc-200 hover:bg-[color:var(--bg-hover)]/50'
            }`}
        >
          <svg class="w-3.5 h-3.5 shrink-0" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="1.8">
            <path stroke-linecap="round" stroke-linejoin="round" d="M12 6.042A8.967 8.967 0 006 3.75c-1.052 0-2.062.18-3 .512v14.25A8.987 8.987 0 016 18c2.305 0 4.408.867 6 2.292m0-14.25a8.966 8.966 0 016-2.292c1.052 0 2.062.18 3 .512v14.25A8.987 8.987 0 0018 18a8.967 8.967 0 00-6 2.292m0-14.25v14.25" />
          </svg>
          <span>文档索引</span>
        </button>
        <button
          type="button"
          onClick={() => navTo('/files')}
          class={`w-full flex items-center gap-2 px-2.5 py-1.5 rounded-md text-[13px] transition
            ${location.pathname.startsWith('/files')
              ? 'bg-[color:var(--accent-soft)] text-[color:var(--accent)]'
              : 'text-zinc-500 hover:text-zinc-200 hover:bg-[color:var(--bg-hover)]/50'
            }`}
        >
          <svg class="w-3.5 h-3.5 shrink-0" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="1.8">
            <path stroke-linecap="round" stroke-linejoin="round" d="M3 7a2 2 0 012-2h4l2 2h8a2 2 0 012 2v8a2 2 0 01-2 2H5a2 2 0 01-2-2V7z" />
          </svg>
          <span>文件浏览</span>
        </button>
        <button
          type="button"
          onClick={() => navTo('/cache-monitoring')}
          class={`w-full flex items-center gap-2 px-2.5 py-1.5 rounded-md text-[13px] transition
            ${location.pathname.startsWith('/cache-monitoring')
              ? 'bg-[color:var(--accent-soft)] text-[color:var(--accent)]'
              : 'text-zinc-500 hover:text-zinc-200 hover:bg-[color:var(--bg-hover)]/50'
            }`}
        >
          <svg class="w-3.5 h-3.5 shrink-0" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="1.8">
            <path stroke-linecap="round" stroke-linejoin="round" d="M9 19v-6a2 2 0 00-2-2H5a2 2 0 00-2 2v6a2 2 0 002 2h2a2 2 0 002-2zm0 0V9a2 2 0 012-2h2a2 2 0 012 2v10m-6 0a2 2 0 002 2h2a2 2 0 002-2m0 0V5a2 2 0 012-2h2a2 2 0 012 2v14a2 2 0 01-2 2h-2a2 2 0 01-2-2z" />
          </svg>
          <span>缓存监控</span>
        </button>
        <button
          type="button"
          onClick={() => { terminal.toggle(); closeIfMobile(); }}
          class={`w-full flex items-center gap-2 px-2.5 py-1.5 rounded-md text-[13px] transition relative
            ${terminal.visible()
              ? 'bg-[color:var(--accent-soft)] text-[color:var(--accent)]'
              : 'text-zinc-500 hover:text-zinc-200 hover:bg-[color:var(--bg-hover)]/50'
            }`}
        >
          <svg class="w-3.5 h-3.5 shrink-0" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2">
            <polyline points="4 17 10 11 4 5" />
            <line x1="12" y1="19" x2="20" y2="19" />
          </svg>
          <span>控制台</span>
          {terminal.connected() && (
            <span title="已连接" class="absolute top-0.5 right-0.5 w-1.5 h-1.5 rounded-full shrink-0 bg-emerald-400"></span>
          )}
        </button>
      </div>

      {/* Footer */}
      <div class="border-t border-[color:var(--border-subtle)] h-10 px-2 flex items-center gap-1">
        <button
          type="button"
          onClick={() => navTo('/settings', { state: { from: stripWebRoot(location.pathname) } })}
          title="设置"
          class="w-7 h-7 rounded-md text-zinc-500 hover:text-zinc-100 hover:bg-[color:var(--bg-hover)] flex items-center justify-center transition shrink-0"
        >
          <svg class="w-4 h-4" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="1.8">
            <path stroke-linecap="round" stroke-linejoin="round" d="M10.325 4.317c.426-1.756 2.924-1.756 3.35 0a1.724 1.724 0 002.573 1.066c1.543-.94 3.31.826 2.37 2.37a1.724 1.724 0 001.065 2.572c1.756.426 1.756 2.924 0 3.35a1.724 1.724 0 00-1.066 2.573c.94 1.543-.826 3.31-2.37 2.37a1.724 1.724 0 00-2.572 1.065c-.426 1.756-2.924 1.756-3.35 0a1.724 1.724 0 00-2.573-1.066c-1.543.94-3.31-.826-2.37-2.37a1.724 1.724 0 00-1.065-2.572c-1.756-.426-1.756-2.924 0-3.35a1.724 1.724 0 001.066-2.573c-.94-1.543.826-3.31 2.37-2.37.996.608 2.296.07 2.572-1.065zM15 12a3 3 0 11-6 0 3 3 0 016 0z" />
          </svg>
        </button>
        <span class="text-[11px] text-zinc-500 truncate flex-1 font-mono" title={server.directory() || '未知'}>
          {shortenPath(server.directory()) || '—'}
        </span>
        <span
          title={server.connected() ? '已连接' : '已断开'}
          class={`w-1.5 h-1.5 rounded-full shrink-0 mr-1 ${server.connected() ? 'bg-emerald-400' : 'bg-zinc-600'}`}
        />
      </div>
    </div>
    </Show>
    </>
  );
}