import { Show, createSignal } from 'solid-js';
import type { Task } from '../api/client';
import { usePlan } from '../context/plan';

interface TaskRerunButtonProps {
  task: Task;
  compact?: boolean;
  class?: string;
}

/** Re-run a completed task: resets git state and starts a fresh agent session. */
export default function TaskRerunButton(props: TaskRerunButtonProps) {
  const plan = usePlan();
  const [running, setRunning] = createSignal(false);
  const [error, setError] = createSignal('');

  const handleRerun = async (e?: Event) => {
    e?.stopPropagation();
    if (!confirm('将清除该任务的运行结果并重新执行 Agent，确定继续？')) {
      return;
    }
    setRunning(true);
    setError('');
    try {
      await plan.rerunTaskById(props.task.id);
    } catch (err: any) {
      setError(err?.message || String(err));
    } finally {
      setRunning(false);
    }
  };

  return (
    <Show when={props.task.status === 'completed'}>
      <div class={props.class} onClick={(e) => e.stopPropagation()}>
        <button
          type="button"
          onClick={handleRerun}
          disabled={running()}
          class={`w-full rounded-lg border border-zinc-600/40 bg-zinc-500/10 hover:bg-zinc-500/20 text-zinc-200 font-medium transition disabled:opacity-50
            ${props.compact ? 'h-7 text-[11px]' : 'h-9 text-[13px]'}`}
        >
          {running() ? '启动中…' : '重新运行'}
        </button>
        <Show when={error()}>
          <p class="mt-1.5 text-[10px] text-red-400 break-words">{error()}</p>
        </Show>
      </div>
    </Show>
  );
}
