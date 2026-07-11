import { Show, createEffect, on, onCleanup, createSignal } from 'solid-js';
import { useSession } from '../context/session';
import { useServer } from '../context/server';
import { usePlan } from '../context/plan';
import { getTask } from '../api/client';
import type { Task } from '../api/client';
import MessageList from './message-list';
import PromptInput from './prompt-input';

const STATUS_LABELS: Record<string, string> = {
  pending: '待处理',
  in_progress: '进行中',
  completed: '已完成',
  failed: '失败',
};

interface TaskAgentPanelProps {
  task: Task | null;
  onClose: () => void;
}

export default function TaskAgentPanel(props: TaskAgentPanelProps) {
  const session = useSession();
  const plan = usePlan();
  const server = useServer();
  const [taskData, setTaskData] = createSignal<Task | null>(null);
  let selectingSessionId = '';

  const mergeTask = (incoming: Task) => {
    setTaskData((prev) => {
      if (!prev) return incoming;
      if ((incoming.updatedAt || 0) < (prev.updatedAt || 0)) return prev;
      const merged = { ...prev, ...incoming };
      if (!incoming.sessionId && prev.sessionId) merged.sessionId = prev.sessionId;
      if (!incoming.planId && prev.planId) merged.planId = prev.planId;
      if (!incoming.title && prev.title) merged.title = prev.title;
      return merged;
    });
  };

  const bindSession = (task: Task) => {
    const targetSessionId = task.sessionId;
    if (!targetSessionId) return;
    if (session.activeSession()?.id === targetSessionId) return;
    if (selectingSessionId === targetSessionId) return;
    selectingSessionId = targetSessionId;
    void session.selectSession(targetSessionId).finally(() => {
      if (selectingSessionId === targetSessionId) selectingSessionId = '';
    });
  };

  createEffect(on(() => props.task, (task) => {
    if (!task) {
      setTaskData(null);
      return;
    }
    const fresh = plan.tasks().find((t) => t.id === task.id) ?? task;
    setTaskData(fresh);
    bindSession(fresh);
  }));

  createEffect(() => {
    const task = props.task;
    if (!task) return;
    const fresh = plan.tasks().find((t) => t.id === task.id);
    if (fresh) {
      mergeTask(fresh);
      if (fresh.sessionId) bindSession(fresh);
    }
  });

  createEffect(() => {
    const task = props.task;
    if (!task) return;
    server.eventTick();
    const last = server.lastEvent();
    if (!last) return;
    if (!['task.started', 'task.updated', 'task.completed', 'task.failed'].includes(last.type)) return;
    const updated = last.properties as Task | undefined;
    if (!updated || updated.id !== task.id) return;
    mergeTask(updated);
    if (updated.sessionId) bindSession(updated);
  });

  createEffect(() => {
    const task = props.task;
    if (!task) return;
    const current = taskData();
    const needsPoll = !current?.sessionId || (current.status !== 'completed' && current.status !== 'failed');
    if (!needsPoll) return;

    const interval = setInterval(async () => {
      try {
        const t = await getTask(task.id);
        mergeTask(t);
        if (t.sessionId) bindSession(t);
      } catch {
        /* ignore poll errors */
      }
    }, 3000);

    onCleanup(() => clearInterval(interval));
  });

  const t = () => taskData();

  return (
    <>
      <Show when={!!props.task}>
        <div class="fixed inset-0 z-[140] bg-black/35 backdrop-blur-[1px]" onClick={props.onClose} />
      </Show>
      <aside
        class={`fixed top-0 right-0 h-[100dvh] z-[150] flex flex-col border-l border-[color:var(--border-subtle)] shadow-2xl transition-transform duration-250 ease-out
          w-full sm:w-[min(520px,92vw)] ${props.task ? 'translate-x-0' : 'translate-x-full pointer-events-none'}`}
        style={{ background: 'var(--bg-base)' }}
        aria-hidden={!props.task}
      >
        <Show when={!!props.task}>
          <div class="shrink-0 border-b border-[color:var(--border-subtle)] safe-top">
            <header class="h-12 flex items-center gap-2 px-3">
            <div class="flex items-center gap-2 flex-1 min-w-0">
              <span class="w-2 h-2 rounded-full bg-blue-400 animate-pulse shrink-0" />
              <span class="text-[13px] font-semibold text-zinc-100 truncate">{t()?.title || '任务 Agent'}</span>
              <Show when={t()?.status}>
                <span class="text-[10px] text-zinc-500 shrink-0">{STATUS_LABELS[t()!.status] || t()!.status}</span>
              </Show>
            </div>
            <Show when={session.loading() || session.hasRunningTools()}>
              <span class="text-[10px] text-[color:var(--accent)] shrink-0">
                {session.hasRunningTools() ? '工具运行中' : '生成中'}
              </span>
            </Show>
            <button
              type="button"
              onClick={props.onClose}
              class="w-7 h-7 rounded-md text-zinc-500 hover:text-zinc-200 hover:bg-[color:var(--bg-hover)] flex items-center justify-center transition shrink-0"
              title="关闭"
            >
              <svg class="w-4 h-4" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2">
                <path stroke-linecap="round" stroke-linejoin="round" d="M6 18L18 6M6 6l12 12" />
              </svg>
            </button>
            </header>
          </div>

          <Show
            when={t()?.sessionId}
            fallback={
              <div class="flex-1 flex items-center justify-center p-6">
                <div class="flex flex-col items-center gap-3 text-center">
                  <svg class="w-6 h-6 text-[color:var(--accent)] animate-spin" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2">
                    <path stroke-linecap="round" stroke-linejoin="round" d="M12 4v4m0 8v4m8-8h-4M8 12H4" />
                  </svg>
                  <p class="text-[13px] text-zinc-400">
                    {t()?.status === 'pending' ? '等待启动…' : '正在启动 Agent…'}
                  </p>
                </div>
              </div>
            }
          >
            <div class="flex-1 flex flex-col min-h-0">
              <MessageList />
              <PromptInput />
            </div>
          </Show>
        </Show>
      </aside>
    </>
  );
}
