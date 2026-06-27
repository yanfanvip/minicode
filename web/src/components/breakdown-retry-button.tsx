import { createSignal, Show } from 'solid-js';
import { usePlan } from '../context/plan';

interface BreakdownRetryButtonProps {
  compact?: boolean;
}

export default function BreakdownRetryButton(props: BreakdownRetryButtonProps) {
  const plan = usePlan();
  const [retrying, setRetrying] = createSignal(false);

  const onRetry = async () => {
    if (retrying()) return;
    setRetrying(true);
    try {
      await plan.retryBreakdown();
    } finally {
      setRetrying(false);
    }
  };

  return (
    <>
      <button
        type="button"
        onClick={onRetry}
        disabled={retrying() || plan.activePlan()?.breakdownStatus === 'in_progress'}
        class={`shrink-0 rounded-md font-medium transition-colors disabled:opacity-50 disabled:cursor-not-allowed
          ${props.compact
            ? 'h-7 px-2.5 text-[11px] bg-red-500/20 text-red-200 hover:bg-red-500/30 border border-red-500/30'
            : 'h-8 px-3 text-[12px] bg-red-500/20 text-red-200 hover:bg-red-500/30 border border-red-500/30'
          }`}
      >
        {retrying() ? '重试中…' : '重试拆分'}
      </button>
      <Show when={plan.breakdownRetryError()}>
        <span class="text-[11px] text-red-400">{plan.breakdownRetryError()}</span>
      </Show>
    </>
  );
}
