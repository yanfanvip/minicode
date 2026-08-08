import { useParams, useNavigate, useLocation } from '@solidjs/router';
import { usePlan } from '../context/plan';
import { useServer } from '../context/server';
import { useMobileNav } from '../context/mobile-nav';
import { downloadPlanExport } from '../api/client';
import { createEffect, on, Show, createSignal, createMemo } from 'solid-js';
import PlanSidebar from '../components/plan-sidebar';
import PlanDocumentView from '../components/plan-document-view';
import PlanKanbanView, { PlanKanbanToolbar } from '../components/plan-kanban-view';
import PlanStartButton from '../components/plan-start-button';
import PlanIntegrationMergeRetryButton from '../components/plan-integration-merge-retry-button';
import PlanMessageList from '../components/plan-message-list';
import PlanPromptInput from '../components/plan-prompt-input';
import NotificationBell from '../components/notification-bell';
import TokenPill from '../components/token-pill';
import { stripWebRoot } from '../lib/webroot';
import { hasPlanDocumentContent } from '../lib/plan-ui';

export type PlanTab = 'chat' | 'document' | 'kanban';

function formatTokens(n: number): string {
  if (n >= 1000) return `${(n / 1000).toFixed(1)}k`;
  return String(n);
}

function getModelLabel(model: string | undefined): string {
  if (!model) return '';
  const parts = model.split('/');
  const name = parts[parts.length - 1];
  return name.replace(/-\d{4}-\d{2}-\d{2}$/, '').replace(/-preview$/, '');
}

function parseTabFromSearch(search: string): PlanTab | null {
  const m = search.match(/[?&]tab=(chat|document|kanban)/);
  return m ? (m[1] as PlanTab) : null;
}

function defaultTabForPlan(hasDraft: boolean, locked: boolean): PlanTab {
  if (locked) return 'kanban';
  if (hasDraft) return 'document';
  return 'chat';
}

export default function PlanDetail() {
  return <PlanDetailContent />;
}

function PlanTabButton(props: {
  label: string;
  active: boolean;
  disabled?: boolean;
  disabledTitle?: string;
  onClick: () => void;
}) {
  return (
    <button
      type="button"
      disabled={props.disabled}
      title={props.disabled ? props.disabledTitle : undefined}
      onClick={props.onClick}
      class={`shrink-0 sm:min-w-[4.5rem] px-2.5 sm:px-4 py-1.5 sm:py-1.5 text-[11px] sm:text-[13px] font-semibold rounded-lg transition-all whitespace-nowrap
        ${props.active
          ? 'bg-[color:var(--accent)] text-[color:var(--on-primary)] shadow-sm ring-1 ring-[color:var(--accent)]/40'
          : 'text-zinc-400 hover:text-zinc-100 hover:bg-[color:var(--bg-hover)]/60'}
        ${props.disabled ? 'opacity-35 cursor-not-allowed hover:text-zinc-400 hover:bg-transparent' : ''}`}
    >
      {props.label}
    </button>
  );
}

function PlanHeaderMetrics(props: { compact?: boolean }) {
  const plan = usePlan();
  const server = useServer();

  return (
    <>
      <Show when={plan.activePlan()?.model && !props.compact}>
        <span class="hidden md:inline text-[10px] text-zinc-400 bg-[color:var(--bg-elevated)] px-2 py-0.5 rounded border border-[color:var(--border-subtle)] font-medium truncate max-w-[100px]">
          {getModelLabel(plan.activePlan()?.model)}
        </span>
      </Show>
      <TokenPill messages={plan.messages} compact={props.compact} />
      <Show when={server.memoryEnabled() && !props.compact}>
        <span
          title={(() => {
            const t = plan.memorySavedTokens();
            if (t > 0) return `Memory 约节省 ~${formatTokens(t)} tokens`;
            if (t < 0) return `Memory 当前增加约 ~${formatTokens(-t)} tokens`;
            return 'Agentic Memory 已启用';
          })()}
          class={`hidden sm:flex items-center gap-1 text-[10px] px-2 py-0.5 rounded border font-medium
            ${plan.memorySavedTokens() < 0 ? 'text-amber-400 bg-amber-400/10 border-amber-400/20' : 'text-emerald-400 bg-emerald-400/10 border-emerald-400/20'}`}
        >
          Memory
          <Show when={plan.memorySavedTokens() > 0}>
            <span class="text-emerald-300">~{formatTokens(plan.memorySavedTokens())}</span>
          </Show>
        </span>
      </Show>
    </>
  );
}

function PlanDetailContent() {
  const plan = usePlan();
  const mobile = useMobileNav();
  const params = useParams();
  const navigate = useNavigate();
  const location = useLocation();
  const [activeTab, setActiveTab] = createSignal<PlanTab>('chat');
  const [prevPlanning, setPrevPlanning] = createSignal(false);

  createEffect(on(() => params.id, (id) => {
    if (id) plan.selectPlan(id);
  }));

  const isLocked = () => plan.activePlan()?.status === 'locked';
  const canViewKanban = createMemo(() => {
    const p = plan.activePlan();
    if (!p) return false;
    if (p.status === 'locked') return true;
    if (p.breakdownStatus === 'in_progress') return true;
    if (plan.tasks().length > 0) return true;
    return false;
  });
  const hasDraft = createMemo(() => {
    const p = plan.activePlan();
    return !!(p?.hasDraft || hasPlanDocumentContent(plan.planDocument()?.content));
  });

  const kanbanCounts = createMemo(() => ({
    total: plan.tasks().length,
    done: plan.tasks().filter((t) => t.status === 'completed').length,
  }));

  const handleExport = () => {
    const p = plan.activePlan();
    if (p) downloadPlanExport(p.id).catch(console.error);
  };

  const exportBtn = (className: string) => (
    <button
      type="button"
      onClick={handleExport}
      class={className}
      title="导出为 Markdown"
    >
      <svg class="w-4 h-4" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="1.8">
        <path stroke-linecap="round" stroke-linejoin="round" d="M4 16v1a3 3 0 003 3h10a3 3 0 003-3v-1m-4-4l-4 4m0 0l-4-4m4 4V4" />
      </svg>
    </button>
  );

  const goTab = (tab: PlanTab) => {
    setActiveTab(tab);
    const base = `/plan/${params.id}`;
    navigate(`${base}?tab=${tab}`, { replace: true });
  };

  // Initial tab when switching plans (not on every draft/status change)
  createEffect(on(
    () => plan.activePlan()?.id,
    (id, prevId) => {
      if (!id || id === prevId) return;
      const locked = plan.activePlan()?.status === 'locked';
      const draft = hasDraft();
      const fromUrl = parseTabFromSearch(location.search);
      if (fromUrl === 'document' && !draft) {
        goTab('chat');
        return;
      }
      if (fromUrl === 'kanban' && !canViewKanban()) {
        goTab(draft ? 'document' : 'chat');
        return;
      }
      if (fromUrl) {
        setActiveTab(fromUrl);
        return;
      }
      goTab(defaultTabForPlan(draft, locked));
    },
  ));

  // Sync tab from URL (e.g. legacy /tasks redirect)
  createEffect(on(() => location.search, (search) => {
    const fromUrl = parseTabFromSearch(search);
    if (!fromUrl || fromUrl === activeTab()) return;
    if (fromUrl === 'document' && !hasDraft()) return;
    if (fromUrl === 'kanban' && !canViewKanban()) return;
    setActiveTab(fromUrl);
  }));

  // Chat → Document when planning completes with draft
  createEffect(on(
    () => [plan.planning(), hasDraft(), activeTab()] as const,
    ([planning, draft, tab]) => {
      if (prevPlanning() && !planning && draft && tab === 'chat') {
        goTab('document');
      }
      setPrevPlanning(planning);
    },
  ));

  // Lock → Kanban
  createEffect(on(() => isLocked(), (locked, wasLocked) => {
    if (locked && wasLocked === false) goTab('kanban');
  }));

  const settingsBtn = () => (
    <button
      type="button"
      onClick={() => navigate('/settings', { state: { from: stripWebRoot(location.pathname) } })}
      class="w-7 h-7 flex items-center justify-center rounded-md text-zinc-500 hover:text-zinc-200 hover:bg-[color:var(--bg-hover)] transition"
      title="设置"
    >
      <svg class="w-4 h-4" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="1.8">
        <path stroke-linecap="round" stroke-linejoin="round" d="M10.325 4.317c.426-1.756 2.924-1.756 3.35 0a1.724 1.724 0 002.573 1.066c1.543-.94 3.31.826 2.37 2.37a1.724 1.724 0 001.065 2.572c1.756.426 1.756 2.924 0 3.35a1.724 1.724 0 00-1.066 2.573c.94 1.543-.826 3.31-2.37 2.37a1.724 1.724 0 00-2.572 1.065c-.426 1.756-2.924 1.756-3.35 0a1.724 1.724 0 00-2.573-1.066c-1.543.94-3.31-.826-2.37-2.37a1.724 1.724 0 00-1.065-2.572c-1.756-.426-1.756-2.924 0-3.35a1.724 1.724 0 001.066-2.573c-.94-1.543.826-3.31 2.37-2.37.996.608 2.296.07 2.572-1.065zM15 12a3 3 0 11-6 0 3 3 0 016 0z" />
      </svg>
    </button>
  );

  return (
    <div class="app-page">
      <PlanSidebar />

      <div class="app-main bg-[color:var(--bg-base)]">
        <header
          class={`app-header border-b border-[color:var(--border-subtle)] ${mobile.isMobile() ? 'safe-top' : ''}`}
          style={{
            background: 'linear-gradient(var(--tint), var(--tint)) rgba(17,17,20,0.9)',
          }}
        >
          {/* Primary row: left tabs | right actions */}
          <div class="flex items-center gap-2 px-2 sm:px-3 h-11 sm:h-12 min-w-0">
            <div class="flex items-center gap-1.5 min-w-0 flex-1 overflow-hidden">
              <Show when={mobile.isMobile()}>
                <button
                  type="button"
                  onClick={() => mobile.toggleSidebar()}
                  class="w-9 h-9 -ml-0.5 rounded-lg text-zinc-300 hover:text-zinc-100 hover:bg-[color:var(--bg-hover)] flex items-center justify-center transition shrink-0"
                  aria-label="打开菜单"
                >
                  <svg class="w-5 h-5" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2"><path stroke-linecap="round" stroke-linejoin="round" d="M4 6h16M4 12h16M4 18h16" /></svg>
                </button>
              </Show>

              <div
                class="flex items-center gap-0.5 sm:gap-1 rounded-xl border border-[color:var(--border-default)] bg-[color:var(--bg-elevated)]/90 p-0.5 sm:p-1 shadow-sm shrink-0"
                role="tablist"
                aria-label="计划视图"
              >
                <PlanTabButton label="对话" active={activeTab() === 'chat'} onClick={() => goTab('chat')} />
                <PlanTabButton
                  label="文档"
                  active={activeTab() === 'document'}
                  disabled={!hasDraft()}
                  disabledTitle="尚无规划文档"
                  onClick={() => hasDraft() && goTab('document')}
                />
                <PlanTabButton
                  label="看板"
                  active={activeTab() === 'kanban'}
                  disabled={!canViewKanban()}
                  disabledTitle="请先开始任务"
                  onClick={() => canViewKanban() && goTab('kanban')}
                />
              </div>

              <Show when={plan.planning() && activeTab() === 'chat'}>
                <span class="hidden sm:flex items-center gap-1 text-[10px] text-[color:var(--accent)] shrink-0">
                  <span class="w-1.5 h-1.5 rounded-full bg-[color:var(--accent)] animate-pulse" />
                  规划中
                </span>
              </Show>
              <Show when={plan.hasRunningTasks()}>
                <span class="flex items-center gap-1 text-[10px] text-blue-400 shrink-0" title="有任务正在执行">
                  <svg class="w-3 h-3 text-blue-400 animate-spin shrink-0" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2">
                    <path stroke-linecap="round" stroke-linejoin="round" d="M12 4v4m0 8v4m8-8h-4M8 12H4" />
                  </svg>
                  执行中
                </span>
              </Show>
            </div>

            <div class="flex items-center gap-1 sm:gap-2 shrink-0 ml-auto">
              <Show when={mobile.isMobile()}>
                <Show when={activeTab() === 'chat'}>
                  <TokenPill messages={plan.messages} compact />
                </Show>
                <Show when={activeTab() === 'document'}>
                  {exportBtn('w-8 h-8 flex items-center justify-center rounded-lg text-zinc-500 hover:text-zinc-200 hover:bg-[color:var(--bg-hover)] transition shrink-0')}
                </Show>
                <Show when={activeTab() === 'kanban'}>
                  <PlanKanbanToolbar compact />
                  <PlanIntegrationMergeRetryButton compact />
                </Show>
              </Show>
              <Show when={!mobile.isMobile()}>
                <Show when={activeTab() === 'chat' || activeTab() === 'kanban'}>
                  <PlanHeaderMetrics />
                </Show>
                <Show when={activeTab() === 'document'}>
                  <PlanStartButton onLocked={() => goTab('kanban')} />
                  {exportBtn('w-7 h-7 flex items-center justify-center rounded-md text-zinc-500 hover:text-zinc-200 hover:bg-[color:var(--bg-hover)] transition')}
                </Show>
                <Show when={activeTab() === 'kanban'}>
                  <PlanKanbanToolbar />
                </Show>
                <PlanIntegrationMergeRetryButton />
                {settingsBtn()}
              </Show>
              <NotificationBell />
            </div>
          </div>
        </header>

        {/* Banners */}
        <Show when={plan.lockError()}>
          <div class="shrink-0 px-3 py-1.5 bg-red-500/10 border-b border-red-500/20 text-[11px] text-red-300">{plan.lockError()}</div>
        </Show>
        <Show when={plan.breakdownRetryError()}>
          <div class="shrink-0 px-3 py-1.5 bg-red-500/10 border-b border-red-500/20 text-[11px] text-red-300">{plan.breakdownRetryError()}</div>
        </Show>
        <Show when={plan.integrationMergeRetryError()}>
          <div class="shrink-0 px-3 py-1.5 bg-red-500/10 border-b border-red-500/20 text-[11px] text-red-300">{plan.integrationMergeRetryError()}</div>
        </Show>
        <Show when={plan.activePlan()?.integrationMergePending && !plan.activePlan()?.integrationMergeError && !plan.integrationMergeRetryError()}>
          <div class="shrink-0 px-3 py-1.5 bg-amber-500/10 border-b border-amber-500/20 text-[11px] text-amber-300">
            计划任务已全部完成，成果尚未合并到主分支。请点击右上角「合并到主分支」。
          </div>
        </Show>
        <Show when={plan.activePlan()?.integrationMergeError && !plan.integrationMergeRetryError()}>
          <div class="shrink-0 px-3 py-1.5 bg-amber-500/10 border-b border-amber-500/20 text-[11px] text-amber-300 break-words">
            <strong>合并到主分支失败：</strong> {plan.activePlan()?.integrationMergeError}
          </div>
        </Show>
        <Show when={plan.archivePath()}>
          <div class="shrink-0 px-3 py-1.5 bg-emerald-500/10 border-b border-emerald-500/20 flex items-center gap-2 text-[11px] text-emerald-300">
            <strong>所有任务已完成。</strong>
            <code class="font-mono text-[10px] truncate">{plan.archivePath()}</code>
            <button type="button" onClick={() => plan.dismissArchiveNotification()} class="ml-auto text-emerald-500 hover:text-emerald-300">×</button>
          </div>
        </Show>
        <Show when={plan.activePlan()?.breakdownWarnings && plan.activePlan()?.breakdownStatus !== 'failed'}>
          <div class="shrink-0 px-3 py-1.5 bg-amber-500/10 border-b border-amber-500/20 text-[11px] text-amber-300">
            <strong>任务分解警告：</strong> {plan.activePlan()?.breakdownWarnings}
          </div>
        </Show>

        {/* View content */}
        <div class="flex-1 flex flex-col min-h-0">
          <Show when={activeTab() === 'chat'}>
            <div class="flex-1 flex flex-col min-h-0">
              <PlanMessageList />
              <Show when={!isLocked()}>
                <PlanPromptInput placeholder="描述需求或提出修改意见…" />
              </Show>
            </div>
          </Show>

          <Show when={activeTab() === 'document'}>
            <div class="flex-1 flex flex-col min-h-0">
              <PlanDocumentView />
              <Show when={!isLocked()}>
                <PlanPromptInput
                  placeholder="提出修改要求，将切换到对话视图…"
                  onSend={() => goTab('chat')}
                />
              </Show>
            </div>
          </Show>

          <Show when={activeTab() === 'kanban'}>
            <PlanKanbanView />
          </Show>
        </div>
      </div>
    </div>
  );
}
