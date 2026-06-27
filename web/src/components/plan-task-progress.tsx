import { For, Show, createMemo } from 'solid-js';
import { useNavigate } from '@solidjs/router';
import { usePlan } from '../context/plan';

const STATUS_DOT: Record<string, string> = {
  pending: 'bg-zinc-500',
  in_progress: 'bg-blue-400 animate-pulse',
  completed: 'bg-emerald-400',
  failed: 'bg-red-400',
};

const STATUS_LABEL: Record<string, string> = {
  pending: '待处理',
  in_progress: '进行中',
  completed: '已完成',
  failed: '失败',
};

export default function PlanTaskProgress() {
  const plan = usePlan();
  const navigate = useNavigate();

  const p = () => plan.activePlan();
  const planId = () => p()?.id;
  const tasks = () => plan.tasks();

  const counts = createMemo(() => ({
    total: tasks().length,
    done: tasks().filter((t) => t.status === 'completed').length,
    running: tasks().filter((t) => t.status === 'in_progress').length,
    failed: tasks().filter((t) => t.status === 'failed').length,
    pending: tasks().filter((t) => t.status === 'pending').length,
  }));

  const ordered = createMemo(() => {
    const order = ['in_progress', 'pending', 'failed', 'completed'];
    return [...tasks()].sort((a, b) => {
      const ai = order.indexOf(a.status);
      const bi = order.indexOf(b.status);
      if (ai !== bi) return ai - bi;
      return a.orderIndex - b.orderIndex;
    });
  });

  const progressPct = () => {
    const c = counts();
    if (c.total === 0) return 0;
    return Math.round((c.done / c.total) * 100);
  };

  return (
    <div class="h-full flex flex-col bg-[color:var(--bg-surface)] border-l border-[color:var(--border-subtle)]">
      <Show when={p()?.breakdownStatus === 'in_progress'}>
        <div class="px-3 py-2 flex items-center gap-2 text-[11px] text-amber-300 bg-amber-400/10 border-b border-amber-400/20 shrink-0">
          <svg class="w-3 h-3 animate-spin shrink-0" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2">
            <path stroke-linecap="round" stroke-linejoin="round" d="M12 4v4m0 8v4m8-8h-4M8 12H4" />
          </svg>
          正在拆分任务…
        </div>
      </Show>

      <div class="px-3 py-3 border-b border-[color:var(--border-subtle)] shrink-0">
        <div class="flex items-center justify-between mb-2">
          <span class="text-[12px] font-semibold text-zinc-200">任务进度</span>
          <Show when={planId()}>
            <button
              type="button"
              onClick={() => navigate(`/plan/${planId()}?tab=kanban`)}
              class="text-[10px] text-zinc-500 hover:text-zinc-300 transition-colors"
            >
              查看看板 →
            </button>
          </Show>
        </div>
        <Show when={counts().total > 0}>
          <div class="h-1.5 rounded-full bg-zinc-800 overflow-hidden mb-2">
            <div
              class="h-full bg-emerald-500 transition-all duration-500"
              style={{ width: `${progressPct()}%` }}
            />
          </div>
          <div class="flex flex-wrap gap-x-3 gap-y-1 text-[10px] text-zinc-500">
            <span>{counts().done}/{counts().total} 完成</span>
            <Show when={counts().running > 0}>
              <span class="text-blue-400">{counts().running} 进行中</span>
            </Show>
            <Show when={counts().failed > 0}>
              <span class="text-red-400">{counts().failed} 失败</span>
            </Show>
          </div>
        </Show>
        <Show when={counts().total === 0 && p()?.breakdownStatus !== 'in_progress'}>
          <p class="text-[11px] text-zinc-500">锁定后将自动生成任务并自动执行。</p>
        </Show>
      </div>

      <div class="flex-1 overflow-y-auto py-1 min-h-0">
        <For each={ordered()}>
          {(task) => (
            <div class="px-3 py-2 flex items-start gap-2 hover:bg-[color:var(--bg-hover)]/40 transition-colors">
              <span class={`w-2 h-2 rounded-full mt-1.5 shrink-0 ${STATUS_DOT[task.status] || STATUS_DOT.pending}`} />
              <div class="flex-1 min-w-0">
                <p class="text-[12px] text-zinc-200 truncate">{task.title}</p>
                <p class="text-[10px] text-zinc-600">{STATUS_LABEL[task.status] || task.status}</p>
              </div>
              <Show when={task.status === 'in_progress'}>
                <button
                  type="button"
                  onClick={() => navigate(`/task/${task.id}`)}
                  class="text-[10px] text-blue-400 hover:text-blue-300 shrink-0"
                >
                  打开
                </button>
              </Show>
            </div>
          )}
        </For>
      </div>
    </div>
  );
}
