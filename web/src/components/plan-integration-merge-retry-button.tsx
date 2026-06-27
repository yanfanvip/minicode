import { Show, createSignal } from 'solid-js';
import { usePlan } from '../context/plan';

interface PlanIntegrationMergeRetryButtonProps {
  /** Icon-only button for narrow headers (mobile). */
  compact?: boolean;
}

/** Shown in the plan header when chain output failed to merge into the default branch. */
export default function PlanIntegrationMergeRetryButton(props: PlanIntegrationMergeRetryButtonProps) {
  const plan = usePlan();
  const [retrying, setRetrying] = createSignal(false);

  const show = () => {
    const p = plan.activePlan();
    if (!p || p.status !== 'locked') return false;
    return Boolean(p.integrationMergeError || p.integrationMergePending);
  };

  const onRetry = async () => {
    if (retrying()) return;
    setRetrying(true);
    try {
      await plan.retryPlanIntegrationMerge();
    } finally {
      setRetrying(false);
    }
  };

  return (
    <Show when={show()}>
      <button
        type="button"
        onClick={onRetry}
        disabled={retrying()}
        title={plan.activePlan()?.integrationMergeError || '将计划成果合并到主分支'}
        aria-label="合并到主分支"
        class={`shrink-0 rounded-md font-medium transition-colors disabled:opacity-50 disabled:cursor-not-allowed
          border border-amber-500/35 bg-amber-500/15 text-amber-200 hover:bg-amber-500/25
          ${props.compact
            ? 'w-8 h-8 flex items-center justify-center'
            : 'h-8 px-3 text-[12px] flex items-center gap-1.5'
          }`}
      >
        <svg class="w-4 h-4 shrink-0" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2">
          <path stroke-linecap="round" stroke-linejoin="round" d="M4 4v5h5M20 20v-5h-5M5 19a9 9 0 0014-7.5M19 5a9 9 0 00-14 7.5" />
        </svg>
        <Show when={!props.compact}>
          <span>{retrying() ? '合并中…' : '合并到主分支'}</span>
        </Show>
      </button>
    </Show>
  );
}
