import { Show, createSignal, createEffect, on } from 'solid-js';
import { usePlan } from '../context/plan';
import PlanMessageList from './plan-message-list';
import PlanPromptInput from './plan-prompt-input';

interface PlanChatDrawerProps {
  /** Force drawer open (mobile full panel). */
  expanded?: boolean;
  /** Hide input — locked plans are read-only. */
  readOnly?: boolean;
  onToggle?: (open: boolean) => void;
}

export default function PlanChatDrawer(props: PlanChatDrawerProps) {
  const plan = usePlan();
  const [internalOpen, setInternalOpen] = createSignal(false);

  createEffect(on(
    () => plan.activePlan()?.id,
    () => setInternalOpen(false),
  ));

  // Auto-expand while agent is revising the plan via drawer.
  createEffect(on(
    () => plan.loading() && !props.expanded,
    (loading) => {
      if (loading) setInternalOpen(true);
    },
  ));

  const open = () => props.expanded ?? internalOpen();
  const toggle = () => {
    if (props.expanded) return;
    const next = !open();
    if (props.onToggle) props.onToggle(next);
    else setInternalOpen(next);
  };

  const readOnly = () => props.readOnly ?? false;

  return (
    <div class={`flex flex-col min-h-0 bg-[color:var(--bg-base)] ${props.expanded ? 'flex-1' : 'shrink-0 border-t border-[color:var(--border-subtle)]'}`}>
      <Show when={!props.expanded}>
        <button
          type="button"
          onClick={toggle}
          class="w-full px-4 py-2.5 flex items-center gap-2 text-[12px] text-zinc-400 hover:text-zinc-200 hover:bg-[color:var(--bg-hover)]/50 transition-colors"
        >
          <svg class="w-4 h-4 shrink-0" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2">
            <path stroke-linecap="round" stroke-linejoin="round" d="M8 12h.01M12 12h.01M16 12h.01M21 12c0 4.418-4.03 8-9 8a9.863 9.863 0 01-4.255-.949L3 20l1.395-3.72C3.512 15.042 3 13.574 3 12c0-4.418 4.03-8 9-8s9 3.582 9 8z" />
          </svg>
          <span class="font-medium">{readOnly() ? '查看讨论历史' : '继续讨论'}</span>
          <Show when={plan.messages().length > 0}>
            <span class="text-[10px] text-zinc-600">({plan.messages().length} 条消息)</span>
          </Show>
          <Show when={plan.loading()}>
            <span class="w-1.5 h-1.5 rounded-full bg-[color:var(--accent)] animate-pulse" />
          </Show>
          <div class="flex-1" />
          <svg
            class={`w-4 h-4 transition-transform ${open() ? 'rotate-180' : ''}`}
            fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2"
          >
            <path stroke-linecap="round" stroke-linejoin="round" d="M5 15l7-7 7 7" />
          </svg>
        </button>
      </Show>

      <Show when={open()}>
        <div class={`flex flex-col min-h-0 ${props.expanded ? 'flex-1' : 'max-h-[min(50vh,420px)] border-t border-[color:var(--border-subtle)]'}`}>
          <div class="flex-1 min-h-0 overflow-hidden">
            <PlanMessageList />
          </div>
          <Show when={!readOnly()}>
            <PlanPromptInput />
          </Show>
        </div>
      </Show>
    </div>
  );
}
