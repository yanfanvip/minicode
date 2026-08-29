import { createEffect, For, Show, createMemo, createSignal, on } from 'solid-js';
import { usePlan } from '../context/plan';
import { useMobileNav } from '../context/mobile-nav';
import MarkdownContent from './markdown-content';
import ModelSelector from './model-selector';
import ReasoningModeSelector from './reasoning-mode-selector';
import type { Task } from '../api/client';
import BreakdownRetryButton from './breakdown-retry-button';
import TaskAgentPanel from './task-agent-panel';
import TaskChainMergeRetry from './task-chain-merge-retry';
import TaskRerunButton from './task-rerun-button';
import { isChainMergeFailed } from '../lib/task-utils';

const STATUS_META: Record<string, { dot: string; badge: string; col: string; label: string }> = {
  pending:     { dot: 'bg-zinc-500',              badge: 'text-zinc-400 bg-zinc-500/10 border-zinc-500/20',          col: 'border-zinc-700/40',    label: '待处理' },
  in_progress: { dot: 'bg-blue-400 animate-pulse', badge: 'text-blue-400 bg-blue-500/10 border-blue-500/20',          col: 'border-blue-500/40',    label: '进行中' },
  completed:   { dot: 'bg-emerald-400',            badge: 'text-emerald-400 bg-emerald-500/10 border-emerald-500/20', col: 'border-emerald-500/40', label: '已完成' },
  failed:      { dot: 'bg-red-400',                badge: 'text-red-400 bg-red-500/10 border-red-500/20',             col: 'border-red-500/40',     label: '失败' },
};

const EFFORT_META: Record<string, { cls: string; label: string }> = {
  S:  { cls: 'text-emerald-400 bg-emerald-500/10 border-emerald-500/25', label: '小' },
  M:  { cls: 'text-blue-400 bg-blue-500/10 border-blue-500/25',          label: '中' },
  L:  { cls: 'text-amber-400 bg-amber-500/10 border-amber-500/25',       label: '大' },
  XL: { cls: 'text-red-400 bg-red-500/10 border-red-500/25',             label: 'XL' },
};

const COMPLEXITY_LABELS: Record<string, string> = { low: '低', medium: '中', high: '高' };
const COMPLEXITY_CLS: Record<string, string> = { low: 'text-emerald-400', medium: 'text-amber-400', high: 'text-red-400' };

const COLUMNS: Array<{ status: Task['status']; label: string }> = [
  { status: 'pending',     label: '待处理' },
  { status: 'in_progress', label: '进行中' },
  { status: 'completed',   label: '已完成' },
  { status: 'failed',      label: '失败' },
];

function TaskDrawer(props: { task: Task | null; onClose: () => void; onOpenAgent: (task: Task) => void }) {
  const plan = usePlan();
  const [starting, setStarting] = createSignal(false);
  const [completing, setCompleting] = createSignal(false);
  const [failing, setFailing] = createSignal(false);
  const [retrying, setRetrying] = createSignal(false);

  const t = () => props.task;
  const depTasks = () => {
    if (!t()) return [];
    return t()!.dependencies.map((id) => plan.tasks().find((x) => x.id === id)).filter(Boolean) as Task[];
  };
  const completedIds = () => new Set(plan.tasks().filter((x) => x.status === 'completed').map((x) => x.id));
  const canStart = () => plan.activePlan()?.status === 'locked' && t()?.status === 'pending' && (t()?.dependencies ?? []).every((d) => completedIds().has(d));
  const blockedBy = () => depTasks().filter((d) => d.status !== 'completed');

  return (
    <>
      <Show when={!!t()}>
        <div class="fixed inset-0 z-[140] bg-black/40 backdrop-blur-[1px]" onClick={props.onClose} />
      </Show>
      <div
        class={`fixed top-0 right-0 h-[100dvh] z-[150] flex flex-col border-l border-[color:var(--border-subtle)] shadow-2xl transition-transform duration-250 ease-out
          w-full sm:w-[420px] sm:max-w-[95vw] safe-top safe-bottom ${t() ? 'translate-x-0' : 'translate-x-full pointer-events-none'}`}
        style={{ background: 'var(--bg-surface)' }}
      >
        <Show when={!!t()}>
          <div class="shrink-0 border-b border-[color:var(--border-subtle)] safe-top">
            <div class="h-12 flex items-center px-4 gap-3">
            <div class="flex items-center gap-2 flex-1 min-w-0">
              <Show when={t()!.status === 'in_progress'}
                fallback={<span class={`w-2.5 h-2.5 rounded-full shrink-0 ${STATUS_META[t()!.status]?.dot || 'bg-zinc-500'}`} />}
              >
                <svg class="w-3.5 h-3.5 text-blue-400 animate-spin shrink-0" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2">
                  <path stroke-linecap="round" stroke-linejoin="round" d="M12 4v4m0 8v4m8-8h-4M8 12H4" />
                </svg>
              </Show>
              <span class="text-[13px] font-semibold text-zinc-100 truncate">{t()!.title}</span>
            </div>
            <button type="button" onClick={props.onClose} class="w-7 h-7 rounded-md text-zinc-500 hover:text-zinc-200 hover:bg-[color:var(--bg-hover)] flex items-center justify-center transition shrink-0">
              <svg class="w-4 h-4" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2"><path stroke-linecap="round" stroke-linejoin="round" d="M6 18L18 6M6 6l12 12" /></svg>
            </button>
            </div>
          </div>
          <div class="flex-1 overflow-y-auto overflow-x-hidden p-4 space-y-5">
            <div class="flex items-center gap-2 flex-wrap">
              <span class={`text-[11px] font-semibold px-2 py-1 rounded-lg border ${STATUS_META[t()!.status]?.badge}`}>{STATUS_META[t()!.status]?.label}</span>
              <span class={`text-[11px] font-bold px-2 py-1 rounded-lg border ${EFFORT_META[t()!.effort]?.cls || EFFORT_META.M.cls}`}>{EFFORT_META[t()!.effort]?.label || t()!.effort} 工作量</span>
              <span class={`text-[11px] font-medium ${COMPLEXITY_CLS[t()!.complexity] || 'text-zinc-400'}`}>{COMPLEXITY_LABELS[t()!.complexity] || t()!.complexity} 复杂度</span>
            </div>
            <Show when={t()!.description}>
              <div>
                <p class="text-[11px] font-semibold text-zinc-500 uppercase tracking-wider mb-1.5">描述</p>
                <MarkdownContent text={t()!.description} />
              </div>
            </Show>
            <Show when={t()!.branchName}>
              <div>
                <p class="text-[11px] font-semibold text-zinc-500 uppercase tracking-wider mb-1.5">分支</p>
                <code class="text-[12px] text-zinc-300 bg-[color:var(--bg-elevated)] px-2.5 py-1.5 rounded-lg border border-[color:var(--border-subtle)] font-mono block w-fit">{t()!.branchName}</code>
              </div>
            </Show>
            <Show when={t()!.status === 'pending' && blockedBy().length > 0}>
              <div class="flex items-start gap-2.5 px-3 py-2.5 rounded-lg bg-amber-500/8 border border-amber-500/20">
                <p class="text-[12px] text-amber-300">被 {blockedBy().length} 个未完成的依赖项阻塞</p>
              </div>
            </Show>
            <TaskChainMergeRetry task={t()!} />
          </div>
          <div class="shrink-0 border-t border-[color:var(--border-subtle)] p-3 space-y-2 safe-bottom">
            <Show when={t()!.status === 'completed' && plan.activePlan()?.status === 'locked'}>
              <TaskRerunButton task={t()!} />
            </Show>
            <div class="flex gap-2">
              <Show when={t()!.status === 'in_progress'}>
                <button
                  type="button"
                  onClick={() => props.onOpenAgent(t()!)}
                  class="flex-1 h-9 rounded-lg bg-blue-500/15 hover:bg-blue-500/25 border border-blue-500/30 text-blue-400 text-[13px] font-medium flex items-center justify-center gap-2 transition"
                >
                  打开 Agent 会话
                </button>
              </Show>
              <Show when={canStart()}>
                <button type="button" onClick={async () => { setStarting(true); try { await plan.startTaskById(t()!.id); } finally { setStarting(false); } }} disabled={starting()} class="flex-1 h-9 rounded-lg bg-[color:var(--accent)] hover:bg-[color:var(--accent-hover)] text-[color:var(--on-primary)] text-[13px] font-semibold transition disabled:opacity-60">
                  {starting() ? '启动中…' : '开始任务'}
                </button>
              </Show>
              <Show when={t()!.status === 'failed'}>
                <button type="button" onClick={async () => { setRetrying(true); try { await plan.retryTaskById(t()!.id); } finally { setRetrying(false); } }} disabled={retrying()} class="flex-1 h-9 rounded-lg bg-red-500/15 hover:bg-red-500/25 border border-red-500/30 text-red-400 text-[13px] font-semibold transition disabled:opacity-60">
                  {retrying() ? '重试中…' : '重试任务'}
                </button>
              </Show>
            </div>
            <Show when={t()!.status === 'in_progress'}>
              <div class="flex gap-2">
                <button type="button" onClick={async () => { setCompleting(true); try { await plan.completeTaskById(t()!.id); } finally { setCompleting(false); } }} disabled={completing()} class="flex-1 h-8 rounded-lg bg-emerald-500/12 border border-emerald-500/25 text-emerald-400 text-[12px] font-medium transition disabled:opacity-50">{completing() ? '完成中…' : '标记完成'}</button>
                <button type="button" onClick={async () => { setFailing(true); try { await plan.failTaskById(t()!.id); } finally { setFailing(false); } }} disabled={failing()} class="flex-1 h-8 rounded-lg bg-red-500/12 border border-red-500/25 text-red-400 text-[12px] font-medium transition disabled:opacity-50">{failing() ? '标记中…' : '标记失败'}</button>
              </div>
            </Show>
          </div>
        </Show>
      </div>
    </>
  );
}

function KanbanCard(props: { task: Task; onSelect: (t: Task) => void }) {
  const plan = usePlan();
  const [starting, setStarting] = createSignal(false);
  const t = () => props.task;
  const completedIds = () => new Set(plan.tasks().filter((x) => x.status === 'completed').map((x) => x.id));
  const canStart = () => plan.activePlan()?.status === 'locked' && t().status === 'pending' && t().dependencies.every((d) => completedIds().has(d));
  const isBlocked = () => t().status === 'pending' && !canStart();
  const sm = () => STATUS_META[t().status] || STATUS_META.pending;

  return (
    <div onClick={() => props.onSelect(t())} class={`group rounded-xl border bg-[color:var(--bg-surface)] p-3.5 cursor-pointer transition-all duration-150 hover:shadow-lg hover:shadow-black/25 hover:border-[color:var(--border-strong)] hover:-translate-y-px ${isBlocked() ? 'opacity-60' : ''} ${sm().col}`}>
      <div class="flex items-start gap-2.5 mb-2">
        <Show when={t().status === 'in_progress'}
          fallback={<span class={`mt-[5px] w-2 h-2 rounded-full shrink-0 ${sm().dot}`} />}
        >
          <svg class="w-3.5 h-3.5 text-blue-400 animate-spin shrink-0 mt-0.5" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2">
            <path stroke-linecap="round" stroke-linejoin="round" d="M12 4v4m0 8v4m8-8h-4M8 12H4" />
          </svg>
        </Show>
        <p class="text-[13px] font-semibold text-zinc-100 leading-snug flex-1">{t().title}</p>
      </div>
      <Show when={t().description}>
        <MarkdownContent text={t().description} class="prose-chat-preview line-clamp-2 mb-2 text-zinc-500" />
      </Show>
      <div class="flex items-center gap-1.5">
        <span class={`text-[9px] font-bold px-1.5 py-0.5 rounded border ${EFFORT_META[t().effort]?.cls || EFFORT_META.M.cls}`}>{t().effort}</span>
        <Show when={isChainMergeFailed(t())}>
          <span class="text-[9px] text-amber-400 font-medium">合并失败</span>
        </Show>
        <div class="flex-1" />
        <Show when={canStart()}>
          <button type="button" onClick={async (e) => { e.stopPropagation(); setStarting(true); try { await plan.startTaskById(t().id); } finally { setStarting(false); } }} disabled={starting()} class="text-[10px] px-2 py-0.5 rounded-md border border-[color:var(--accent)]/50 bg-[color:var(--accent-soft)] text-[color:var(--accent)] transition-colors disabled:opacity-50 font-medium">{starting() ? '…' : '开始'}</button>
        </Show>
      </div>
    </div>
  );
}

export default function PlanKanbanView() {
  const plan = usePlan();
  const mobile = useMobileNav();
  const [selectedTask, setSelectedTask] = createSignal<Task | null>(null);
  const [agentTask, setAgentTask] = createSignal<Task | null>(null);
  const [mobileColumn, setMobileColumn] = createSignal<Task['status']>('pending');

  const openAgent = (task: Task) => {
    setSelectedTask(null);
    setAgentTask(task);
  };

  createEffect(() => {
    const sel = selectedTask();
    if (!sel) return;
    const fresh = plan.tasks().find((t) => t.id === sel.id);
    if (fresh) setSelectedTask(fresh);
  });

  const byStatus = (status: Task['status']) =>
    plan.tasks().filter((t) => t.status === status).sort((a, b) => a.orderIndex - b.orderIndex);

  // Mobile: jump to the failed column when a task transitions from in_progress → failed.
  createEffect(on(
    () => plan.tasks().map((t) => `${t.id}:${t.status}`).join('|'),
    (snapshot, prev) => {
      if (!mobile.isMobile() || !prev) return;
      const prevMap = new Map<string, string>();
      for (const part of prev.split('|')) {
        const [id, status] = part.split(':');
        if (id && status) prevMap.set(id, status);
      }
      for (const t of plan.tasks()) {
        if (prevMap.get(t.id) === 'in_progress' && t.status === 'failed') {
          setMobileColumn('failed');
          return;
        }
      }
    },
  ));

  return (
    <div class="flex-1 flex flex-col min-h-0">
      <Show when={plan.activePlan()?.breakdownStatus === 'in_progress'}>
        <div class="px-4 py-2 flex items-center gap-2 text-[12px] text-amber-300 bg-amber-400/8 border-b border-amber-400/20 shrink-0">
          <svg class="w-3.5 h-3.5 animate-spin shrink-0" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2"><path stroke-linecap="round" stroke-linejoin="round" d="M12 4v4m0 8v4m8-8h-4M8 12H4" /></svg>
          AI 正在分析计划并生成任务…
        </div>
      </Show>
      <Show when={plan.activePlan()?.breakdownStatus === 'failed'}>
        <div class="px-4 py-2 flex items-center gap-3 text-[12px] text-red-300 bg-red-400/8 border-b border-red-400/20 shrink-0">
          <span class="flex-1 min-w-0">任务拆分失败<Show when={plan.activePlan()?.breakdownWarnings}>{' — '}{plan.activePlan()?.breakdownWarnings}</Show></span>
          <BreakdownRetryButton compact />
        </div>
      </Show>

      <div class="flex-1 overflow-hidden min-h-0 flex flex-col md:block">
        {/* Mobile: column tabs + single-column list */}
        <Show when={mobile.isMobile()}>
          <div class="shrink-0 flex gap-1 p-2 overflow-x-auto hide-scrollbar border-b border-[color:var(--border-subtle)] max-w-full">
            <For each={COLUMNS}>
              {(col) => {
                const count = () => byStatus(col.status).length;
                const sm = STATUS_META[col.status];
                const active = () => mobileColumn() === col.status;
                return (
                  <button
                    type="button"
                    onClick={() => setMobileColumn(col.status)}
                    class={`shrink-0 flex items-center gap-1.5 px-3 py-1.5 rounded-lg text-[12px] font-semibold transition
                      ${active()
                        ? `${sm.badge} ring-1 ring-inset ring-white/5`
                        : 'text-zinc-500 bg-[color:var(--bg-elevated)] border border-[color:var(--border-subtle)]'
                      }`}
                  >
                    <span class={`w-1.5 h-1.5 rounded-full ${sm.dot}`} />
                    {col.label}
                    <span class="text-[10px] opacity-70 tabular-nums">{count()}</span>
                  </button>
                );
              }}
            </For>
          </div>
          <div class="flex-1 overflow-y-auto p-3 space-y-2 min-h-0">
            <For each={byStatus(mobileColumn())}>{(task) => <KanbanCard task={task} onSelect={setSelectedTask} />}</For>
            <Show when={byStatus(mobileColumn()).length === 0}>
              <div class="py-16 flex items-center justify-center">
                <span class="text-[12px] text-zinc-600">暂无任务</span>
              </div>
            </Show>
          </div>
        </Show>

        {/* Desktop: horizontal kanban */}
        <div class="hidden md:block flex-1 overflow-x-auto overflow-y-hidden min-h-0 h-full">
          <div class="flex h-full gap-3 p-4 w-full min-h-[280px]">
            <For each={COLUMNS}>
              {(col) => {
                const colTasks = () => byStatus(col.status);
                const sm = STATUS_META[col.status];
                return (
                  <div class="flex-1 min-w-[220px] flex flex-col gap-2">
                    <div class="flex items-center gap-2 px-1">
                      <span class={`w-2 h-2 rounded-full ${sm.dot}`} />
                      <span class="text-[12px] font-semibold text-zinc-300">{col.label}</span>
                      <span class={`text-[10px] font-semibold px-1.5 py-0.5 rounded-full border ${sm.badge}`}>{colTasks().length}</span>
                    </div>
                    <div class={`flex-1 overflow-y-auto rounded-xl border p-2 space-y-2 ${colTasks().length === 0 ? 'border-dashed border-[color:var(--border-subtle)]' : 'border-[color:var(--border-subtle)] bg-[color:var(--bg-elevated)]/30'}`}>
                      <For each={colTasks()}>{(task) => <KanbanCard task={task} onSelect={setSelectedTask} />}</For>
                      <Show when={colTasks().length === 0}>
                        <div class="h-20 flex items-center justify-center"><span class="text-[11px] text-zinc-700">暂无任务</span></div>
                      </Show>
                    </div>
                  </div>
                );
              }}
            </For>
          </div>
        </div>
      </div>

      <TaskDrawer
        task={selectedTask()}
        onClose={() => setSelectedTask(null)}
        onOpenAgent={openAgent}
      />
      <TaskAgentPanel task={agentTask()} onClose={() => setAgentTask(null)} />
    </div>
  );
}

export function PlanKanbanToolbar(props: { compact?: boolean } = {}) {
  const plan = usePlan();
  const [startingAll, setStartingAll] = createSignal(false);
  const [startError, setStartError] = createSignal('');

  const counts = createMemo(() => ({
    total: plan.tasks().length,
    done: plan.tasks().filter((t) => t.status === 'completed').length,
    running: plan.tasks().filter((t) => t.status === 'in_progress').length,
  }));

  const completedIds = () => new Set(plan.tasks().filter((t) => t.status === 'completed').map((t) => t.id));
  const eligibleCount = () => plan.tasks().filter((t) => t.status === 'pending' && t.dependencies.every((d) => completedIds().has(d))).length;
  const progress = () => counts().total > 0 ? Math.round((counts().done / counts().total) * 100) : 0;
  const controlsDisabled = () => plan.activePlan()?.breakdownStatus === 'in_progress';

  return (
    <>
      <Show when={startError()}>
        <span class="text-[10px] text-red-400 max-w-[120px] truncate" title={startError()}>{startError()}</span>
      </Show>
      <ModelSelector
        selectedModel={plan.selectedModel}
        models={plan.models}
        onSelect={plan.selectModel}
        placement="bottom"
      />
      <ReasoningModeSelector
        ui={plan.reasoningUI}
        value={plan.reasoningMode}
        onChange={plan.setReasoningMode}
        disabled={controlsDisabled}
        placement="bottom"
      />
      <Show when={counts().total > 0}>
        <div class={`items-center gap-2 px-2 py-1 rounded-md bg-[color:var(--bg-elevated)] border border-[color:var(--border-subtle)] shrink-0 ${props.compact ? 'flex' : 'hidden sm:flex'}`}>
          <div class={`h-1 rounded-full bg-zinc-800 overflow-hidden ${props.compact ? 'w-10' : 'w-14'}`}>
            <div class="h-full rounded-full bg-emerald-400 transition-all duration-500" style={{ width: `${progress()}%` }} />
          </div>
          <span class="text-[10px] text-zinc-400 tabular-nums">{counts().done}/{counts().total}</span>
        </div>
      </Show>
      <Show when={plan.activePlan()?.status === 'locked' && eligibleCount() > 0}>
        <button
          type="button"
          onClick={async () => {
            setStartingAll(true);
            setStartError('');
            try { await plan.startAllTasks(); } catch (e: any) { setStartError(e?.message || String(e)); } finally { setStartingAll(false); }
          }}
          disabled={startingAll()}
          class="shrink-0 h-8 sm:h-7 px-2.5 rounded-md bg-[color:var(--accent)] hover:bg-[color:var(--accent-hover)] text-[color:var(--on-primary)] text-[11px] font-semibold transition disabled:opacity-60"
        >
          {startingAll() ? '启动中…' : props.compact ? `开始 ${eligibleCount()}` : `开始 ${eligibleCount()} 个`}
        </button>
      </Show>
    </>
  );
}
