import { Show, createSignal } from 'solid-js';
import type { Task } from '../api/client';
import { isChainMergeFailed } from '../lib/task-utils';
import { usePlan } from '../context/plan';

interface TaskChainMergeRetryProps {
  task: Task;
  compact?: boolean;
}

/** Shown when a chain task completed but merging into the chain branch failed. */
export default function TaskChainMergeRetry(props: TaskChainMergeRetryProps) {
  const plan = usePlan();
  const [merging, setMerging] = createSignal(false);
  const [error, setError] = createSignal('');

  const handleMerge = async (e?: Event) => {
    e?.stopPropagation();
    setMerging(true);
    setError('');
    try {
      await plan.retryChainMergeById(props.task.id);
    } catch (err: any) {
      setError(err?.message || String(err));
    } finally {
      setMerging(false);
    }
  };

  return (
    <Show when={isChainMergeFailed(props.task)}>
      <div
        class={`rounded-lg border border-amber-500/25 bg-amber-500/8 ${props.compact ? 'px-2 py-1.5 space-y-1.5' : 'px-3 py-2.5 space-y-2'}`}
        onClick={(e) => e.stopPropagation()}
      >
        <div class="flex items-start gap-2">
          <svg class="w-3.5 h-3.5 text-amber-400 shrink-0 mt-0.5" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2">
            <path stroke-linecap="round" stroke-linejoin="round" d="M12 9v2m0 4h.01M10.29 3.86L1.82 18a2 2 0 001.71 3h16.94a2 2 0 001.71-3L13.71 3.86a2 2 0 00-3.42 0z" />
          </svg>
          <div class="flex-1 min-w-0">
            <p class={`font-medium text-amber-300 ${props.compact ? 'text-[10px]' : 'text-[12px]'}`}>合并到链分支失败</p>
            <p class={`text-amber-300/80 break-words ${props.compact ? 'text-[10px] line-clamp-2' : 'text-[11px]'}`} title={props.task.prError}>
              {props.task.prError?.replace(/^chain merge failed:\s*/i, '')}
            </p>
          </div>
        </div>
        <button
          type="button"
          onClick={handleMerge}
          disabled={merging()}
          class={`w-full rounded-lg border border-amber-500/40 bg-amber-500/15 hover:bg-amber-500/25 text-amber-200 font-medium transition disabled:opacity-50
            ${props.compact ? 'h-7 text-[11px]' : 'h-8 text-[12px]'}`}
        >
          {merging() ? '合并中…' : '重新合并'}
        </button>
        <Show when={error()}>
          <p class="text-[10px] text-red-400 break-words">{error()}</p>
        </Show>
      </div>
    </Show>
  );
}
