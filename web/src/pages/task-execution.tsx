import { useParams, useNavigate } from '@solidjs/router';
import { useSession } from '../context/session';
import { usePlan } from '../context/plan';
import { useServer } from '../context/server';
import { createEffect, on, createSignal, Show, onCleanup } from 'solid-js';
import MessageList from '../components/message-list';
import PromptInput from '../components/prompt-input';
import TaskChainMergeRetry from '../components/task-chain-merge-retry';
import TaskRerunButton from '../components/task-rerun-button';
import Breadcrumb from '../components/breadcrumb';
import MobileHeader from '../components/mobile-header';
import { getTask } from '../api/client';

function getModelLabel(model: string | undefined): string {
  if (!model) return '';
  const parts = model.split('/');
  const name = parts[parts.length - 1];
  return name.replace(/-\d{4}-\d{2}-\d{2}$/, '').replace(/-preview$/, '');
}

const STATUS_LABELS: Record<string, string> = {
  pending: '待处理',
  in_progress: '进行中',
  completed: '已完成',
  failed: '失败',
};

const STATUS_STYLES: Record<string, string> = {
  pending: 'bg-zinc-500/15 text-zinc-400 border-zinc-500/20',
  in_progress: 'bg-blue-500/15 text-blue-400 border-blue-500/20',
  completed: 'bg-emerald-500/15 text-emerald-400 border-emerald-500/20',
  failed: 'bg-red-500/15 text-red-400 border-red-500/20',
};

const EFFORT_COLORS: Record<string, string> = {
  S: 'bg-emerald-500/15 text-emerald-400 border-emerald-500/20',
  M: 'bg-blue-500/15 text-blue-400 border-blue-500/20',
  L: 'bg-amber-500/15 text-amber-400 border-amber-500/20',
  XL: 'bg-red-500/15 text-red-400 border-red-500/20',
};

export default function TaskExecution() {
  return <TaskExecutionContent />;
}

function TaskExecutionContent() {
  const session = useSession();
  const plan = usePlan();
  const server = useServer();
  const params = useParams();
  const navigate = useNavigate();
  const [taskData, setTaskData] = createSignal<any>(null);
  const [loading, setLoading] = createSignal(true);
  let selectingSessionId = '';

  const bindTaskSession = (targetSessionId?: string) => {
    if (!targetSessionId) return;
    if (session.activeSession()?.id === targetSessionId) return;
    if (selectingSessionId === targetSessionId) return;
    selectingSessionId = targetSessionId;
    void session.selectSession(targetSessionId).finally(() => {
      if (selectingSessionId === targetSessionId) selectingSessionId = '';
    });
  };

  // Merge incoming task data, preferring newer timestamps and preserving
  // non-empty values when the incoming data has empty/missing values.
  const mergeTaskData = (incoming: any) => {
    setTaskData((prev) => {
      if (!prev) return incoming;
      // Keep the version with the newer updatedAt
      if ((incoming.updatedAt || 0) < (prev.updatedAt || 0)) return prev;
      // Merge: incoming overwrites prev, but preserve non-empty identity fields.
      // Some task push payloads are partial and may carry empty/undefined sessionId,
      // which would otherwise flip MessageList in/out and look like full-page flashing.
      const merged = { ...prev, ...incoming };
      if (!incoming.sessionId && prev.sessionId) merged.sessionId = prev.sessionId;
      if (!incoming.planId && prev.planId) merged.planId = prev.planId;
      if (!incoming.title && prev.title) merged.title = prev.title;
      return merged;
    });
  };

  // Sync taskData with plan context (reactive to SSE updates)
  createEffect(() => {
    const id = params.id;
    if (!id) return;
    const fromContext = plan.tasks().find((t) => t.id === id);
    if (fromContext) {
      mergeTaskData(fromContext);
      bindTaskSession(fromContext.sessionId);
    }
  });

  // Also handle SSE task events directly (in case plan context isn't loaded)
  createEffect(() => {
    const id = params.id;
    if (!id) return;
    // Access eventTick to make this reactive
    server.eventTick();
    const last = server.lastEvent();
    if (!last) return;

    const taskEventTypes = ['task.started', 'task.updated', 'task.completed', 'task.failed'];
    if (!taskEventTypes.includes(last.type)) return;

    const updated = last.properties;
    if (updated?.id !== id) return;

    mergeTaskData(updated);
    bindTaskSession(updated.sessionId);
  });

  // Initial load: find from plan context or fetch from API
  createEffect(on(() => params.id, async (id) => {
    if (!id) return;
    const fromContext = plan.tasks().find((t) => t.id === id);
    if (fromContext) {
      mergeTaskData(fromContext);
      setLoading(false);
      bindTaskSession(fromContext.sessionId);
    } else {
      try {
        const t = await getTask(id);
        mergeTaskData(t);
        setLoading(false);
        bindTaskSession(t?.sessionId);
      } catch (e) {
        console.error('fetch task failed:', e);
        setLoading(false);
      }
    }
  }, { defer: true }));

  // Poll for task updates when: no sessionId yet, or task is in a non-terminal state
  createEffect(() => {
    const id = params.id;
    if (!id) return;

    const task = taskData();
    const needsPoll = !task?.sessionId || (task.status !== 'completed' && task.status !== 'failed');

    if (!needsPoll) return;

    const interval = setInterval(async () => {
      try {
        const t = await getTask(id);
        mergeTaskData(t);
        bindTaskSession(t?.sessionId);
      } catch (e) {
        // ignore poll errors
      }
    }, 3000);

    onCleanup(() => clearInterval(interval));
  });

  const breadcrumbs = () => {
    const task = taskData();
    const p = plan.activePlan();
    const items: Array<{ label: string; href?: string }> = [
      { label: '计划', href: '/plan' },
    ];
    if (p) {
      items.push({ label: p.title || '计划', href: `/plan/${p.id}` });
    }
    if (task) {
      items.push({ label: task.title || '任务' });
    }
    return items;
  };

  return (
    <div class="app-page">
      <div class="app-main bg-[color:var(--bg-base)]">
        <MobileHeader
          title={taskData()?.title || '任务执行'}
          showMenu={false}
        />
        {/* Header */}
        <header class="app-header hidden md:flex h-12 border-b border-[color:var(--border-subtle)] items-center px-4 backdrop-blur-sm" style={{ background: 'linear-gradient(var(--tint), var(--tint)) rgba(17,17,20,0.8)' }}>
          <div class="flex items-center gap-2 min-w-0 flex-1">
            <Breadcrumb items={breadcrumbs()} />

            <Show when={taskData()}>
              <span class={`text-[10px] font-medium px-1.5 py-0.5 rounded border ${STATUS_STYLES[taskData()?.status] || STATUS_STYLES.pending}`}>
                {STATUS_LABELS[taskData()?.status ?? ''] || taskData()?.status?.replace('_', ' ')}
              </span>
              <span class={`text-[10px] font-medium px-1.5 py-0.5 rounded border ${EFFORT_COLORS[taskData()?.effort] || EFFORT_COLORS.M}`}>
                {taskData()?.effort}
              </span>
            </Show>

            <Show when={session.loading() || session.hasRunningTools()}>
              <span class="flex items-center gap-1 text-[11px] text-[color:var(--accent)] ml-1">
                <span class="w-1.5 h-1.5 rounded-full bg-[color:var(--accent)] animate-pulse" />
                {session.hasRunningTools() ? '工具运行中' : '生成中'}
              </span>
            </Show>
          </div>

          <div class="flex items-center gap-2 shrink-0">
            <Show when={taskData()?.status === 'completed' && plan.activePlan()?.status === 'locked'}>
              <div class="hidden sm:block w-28">
                <TaskRerunButton task={taskData()!} compact />
              </div>
            </Show>
            <Show when={session.activeSession()?.model}>
              <span class="text-[11px] text-zinc-400 bg-[color:var(--bg-elevated)] px-2 py-1 rounded-md border border-[color:var(--border-subtle)] font-medium">
                {getModelLabel(session.activeSession()?.model)}
              </span>
            </Show>
            <Show when={taskData()?.branchName}>
              <span
                class="hidden sm:flex items-center gap-1.5 text-[11px] text-zinc-500 px-2 py-1 rounded-md border border-[color:var(--border-subtle)] bg-[color:var(--bg-elevated)] font-mono"
              >
                <svg class="w-3 h-3" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="1.8">
                  <path stroke-linecap="round" stroke-linejoin="round" d="M6 3v12" />
                  <path stroke-linecap="round" stroke-linejoin="round" d="M18 9a3 3 0 100 6 3 3 0 000-6z" />
                  <path stroke-linecap="round" stroke-linejoin="round" d="M6 21a3 3 0 100-6 3 3 0 000 6z" />
                </svg>
                {taskData()?.branchName}
              </span>
            </Show>
            <button
              type="button"
              onClick={() => navigate('/settings')}
              class="w-7 h-7 flex items-center justify-center rounded-md text-zinc-500 hover:text-zinc-200 hover:bg-[color:var(--bg-hover)] transition"
              title="设置"
            >
              <svg class="w-4 h-4" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="1.8">
                <path stroke-linecap="round" stroke-linejoin="round" d="M10.325 4.317c.426-1.756 2.924-1.756 3.35 0a1.724 1.724 0 002.573 1.066c1.543-.94 3.31.826 2.37 2.37a1.724 1.724 0 001.065 2.572c1.756.426 1.756 2.924 0 3.35a1.724 1.724 0 00-1.066 2.573c.94 1.543-.826 3.31-2.37 2.37a1.724 1.724 0 00-2.572 1.065c-.426 1.756-2.924 1.756-3.35 0a1.724 1.724 0 00-2.573-1.066c-1.543.94-3.31-.826-2.37-2.37a1.724 1.724 0 00-1.065-2.572c-1.756-.426-1.756-2.924 0-3.35a1.724 1.724 0 001.066-2.573c-.94-1.543.826-3.31 2.37-2.37.996.608 2.296.07 2.572-1.065zM15 12a3 3 0 11-6 0 3 3 0 016 0z" />
              </svg>
            </button>
          </div>
        </header>

        {/* Main content */}
        <Show
          when={taskData()?.sessionId}
          fallback={
            <div class="flex-1 flex items-center justify-center">
              <div class="flex flex-col items-center gap-3">
                <svg class="w-6 h-6 text-[color:var(--accent)] animate-spin" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2">
                  <path stroke-linecap="round" stroke-linejoin="round" d="M12 4v4m0 8v4m8-8h-4M8 12H4m13.657-5.657l-2.829 2.829M9.172 14.828l-2.829 2.829m11.314 0l-2.829-2.829M9.172 9.172L6.343 6.343" />
                </svg>
                <p class="text-[13px] text-zinc-400">
                  {taskData()?.status === 'pending' ? '等待启动…' : '正在启动任务…'}
                </p>
              </div>
            </div>
          }
        >
          <Show when={taskData()}>
            <div class="shrink-0 px-4 py-2 border-b border-[color:var(--border-subtle)] space-y-2 md:hidden">
              <TaskChainMergeRetry task={taskData()!} compact />
              <Show when={taskData()!.status === 'completed' && plan.activePlan()?.status === 'locked'}>
                <TaskRerunButton task={taskData()!} compact />
              </Show>
            </div>
          </Show>
          <MessageList />
          <PromptInput />
        </Show>
      </div>
    </div>
  );
}