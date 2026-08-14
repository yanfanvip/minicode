import { Show, createMemo, createSignal } from 'solid-js';
import { usePlan } from '../context/plan';

interface PlanStartButtonProps {
  /** After lock succeeds, or when user opens the task kanban from document view. */
  onLocked?: () => void;
  compact?: boolean;
}

export default function PlanStartButton(props: PlanStartButtonProps) {
  const plan = usePlan();
  const [starting, setStarting] = createSignal(false);

  const goKanban = () => props.onLocked?.();

  const state = createMemo(() => {
    const p = plan.activePlan();
    if (!p) return { kind: 'disabled' as const };

    const ts = plan.tasks();
    const counts = {
      total: ts.length,
      done: ts.filter((t) => t.status === 'completed').length,
      running: ts.filter((t) => t.status === 'in_progress').length,
    };

    if (p.status === 'locked') {
      if (p.allTasksCompleted) return { kind: 'done' as const, counts };
      if (p.breakdownStatus === 'failed') return { kind: 'retry' as const };
      if (p.breakdownStatus === 'in_progress') return { kind: 'breakdown' as const };
      if (counts.running > 0) return { kind: 'running' as const, counts };
      if (counts.total > 0) return { kind: 'viewTasks' as const, counts };
      // Locked, breakdown not finished yet (waiting or just started)
      return { kind: 'breakdown' as const };
    }

    if (p.status === 'open') {
      if (plan.locking()) return { kind: 'locking' as const };
      if (plan.planning()) return { kind: 'planning' as const };
      if (p.hasDraft) {
        return { kind: 'start' as const };
      }
    }

    return { kind: 'disabled' as const };
  });

  const handleLock = async () => {
    if (starting()) return;
    setStarting(true);
    try {
      await plan.lockPlan();
      props.onLocked?.();
    } finally {
      setStarting(false);
    }
  };

  const handleRetry = async () => {
    if (starting()) return;
    setStarting(true);
    try {
      await plan.retryBreakdown();
    } finally {
      setStarting(false);
    }
  };

  const s = () => state().kind;
  const compact = () => !!props.compact;

  const kanbanBtnClass =
    'h-8 sm:h-7 px-2.5 rounded-md flex items-center gap-1.5 text-[11px] font-semibold shrink-0 bg-[color:var(--accent-soft)] text-[color:var(--accent)] border border-[color:var(--accent)]/30 hover:bg-[color:var(--accent)]/20 transition-colors';

  return (
    <>
      <Show when={s() === 'start'}>
        <button
          type="button"
          onClick={handleLock}
          disabled={starting()}
          title="锁定计划、拆分任务并自动执行"
          class="h-7 px-2.5 rounded-md flex items-center gap-1.5 text-[11px] font-semibold bg-[color:var(--accent)] hover:bg-[color:var(--accent-hover)] text-[color:var(--on-primary)] shadow-sm transition-colors disabled:opacity-50"
        >
          <svg class="w-3.5 h-3.5" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2.5">
            <path stroke-linecap="round" stroke-linejoin="round" d="M5 3l14 9-14 9V3z" />
          </svg>
          {starting() ? '启动中…' : compact() ? '开始' : '开始任务'}
        </button>
      </Show>
      <Show when={s() === 'planning'}>
        <span
          title="正在修订方案，可用输入框旁的取消按钮中止"
          class="h-7 px-2.5 rounded-md flex items-center gap-1.5 text-[11px] font-medium text-amber-300 bg-amber-500/10 border border-amber-500/25"
        >
          <svg class="w-3 h-3 animate-spin" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2"><path stroke-linecap="round" stroke-linejoin="round" d="M12 4v4m0 8v4m8-8h-4M8 12H4" /></svg>
          {compact() ? '修订中' : '方案修订中…'}
        </span>
      </Show>
      <Show when={s() === 'locking'}>
        <span class="h-7 px-2.5 rounded-md flex items-center gap-1.5 text-[11px] font-medium text-amber-300 bg-amber-500/10 border border-amber-500/25">
          <svg class="w-3 h-3 animate-spin" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2"><path stroke-linecap="round" stroke-linejoin="round" d="M12 4v4m0 8v4m8-8h-4M8 12H4" /></svg>
          生成规划中…
        </span>
      </Show>
      <Show when={s() === 'breakdown'}>
        <button
          type="button"
          onClick={goKanban}
          title="打开任务看板查看拆分进度"
          class={kanbanBtnClass}
        >
          <svg class="w-3 h-3 animate-spin" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2"><path stroke-linecap="round" stroke-linejoin="round" d="M12 4v4m0 8v4m8-8h-4M8 12H4" /></svg>
          {compact() ? '拆分中' : '拆分任务中…'}
        </button>
      </Show>
      <Show when={s() === 'running'}>
        <button type="button" onClick={goKanban} title="打开任务看板" class={kanbanBtnClass}>
          <span class="w-1.5 h-1.5 rounded-full bg-[color:var(--accent)] animate-pulse" />
          {compact() ? `${state().counts!.running} 运行` : `${state().counts!.running} 运行中 · 看板`}
        </button>
      </Show>
      <Show when={s() === 'viewTasks'}>
        <button type="button" onClick={goKanban} title="打开任务看板" class={kanbanBtnClass}>
          <svg class="w-3.5 h-3.5" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2">
            <path stroke-linecap="round" stroke-linejoin="round" d="M9 17V7m0 10a2 2 0 01-2 2H5a2 2 0 01-2-2V7a2 2 0 012-2h2a2 2 0 012 2m0 10a2 2 0 002 2h2a2 2 0 002-2M9 7a2 2 0 012-2h2a2 2 0 012 2m0 10V7m0 10a2 2 0 002 2h2a2 2 0 002-2V7a2 2 0 00-2-2h-2a2 2 0 00-2 2" />
          </svg>
          {compact() ? `看板 ${state().counts!.done}/${state().counts!.total}` : `看板 (${state().counts!.done}/${state().counts!.total})`}
        </button>
      </Show>
      <Show when={s() === 'done'}>
        <button type="button" onClick={goKanban} title="打开任务看板" class={kanbanBtnClass}>
          查看看板
        </button>
      </Show>
      <Show when={s() === 'retry'}>
        <button type="button" onClick={handleRetry} disabled={starting()} class="h-7 px-2.5 rounded-md text-[11px] font-semibold bg-red-500/15 text-red-300 border border-red-500/30 hover:bg-red-500/25 transition-colors disabled:opacity-50">
          {starting() ? '重试中…' : '重试拆分'}
        </button>
      </Show>
      <Show when={s() === 'disabled'}>
        <span title="先与 Agent 讨论需求" class="h-7 px-2.5 rounded-md flex items-center gap-1.5 text-[11px] font-semibold bg-zinc-800 text-zinc-600 border border-zinc-700/50 cursor-not-allowed">
          <svg class="w-3 h-3" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2.5"><path stroke-linecap="round" stroke-linejoin="round" d="M5 3l14 9-14 9V3z" /></svg>
          开始任务
        </span>
      </Show>
    </>
  );
}
