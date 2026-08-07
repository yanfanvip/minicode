import { createSignal, For, Show } from 'solid-js';
import type { ReasoningMode, ReasoningUI } from '../lib/reasoning-mode';
import { REASONING_EFFORT_OPTIONS, REASONING_TOGGLE_OPTIONS } from '../lib/reasoning-mode';

interface ReasoningModeSelectorProps {
  ui: () => ReasoningUI | null;
  value: () => ReasoningMode;
  onChange: (mode: ReasoningMode) => void;
  disabled?: () => boolean;
  placement?: 'top' | 'bottom';
}

export default function ReasoningModeSelector(props: ReasoningModeSelectorProps) {
  const [open, setOpen] = createSignal(false);

  const options = () => (props.ui() === 'toggle' ? REASONING_TOGGLE_OPTIONS : REASONING_EFFORT_OPTIONS);

  const currentLabel = () => {
    const opt = options().find((o) => o.value === props.value());
    return opt?.label ?? '思考';
  };

  const handleSelect = (mode: ReasoningMode) => {
    props.onChange(mode);
    setOpen(false);
  };

  return (
    <Show when={props.ui()}>
      <div class="relative">
        <button
          type="button"
          disabled={props.disabled?.()}
          onClick={() => !props.disabled?.() && setOpen(!open())}
          class="flex items-center gap-1.5 px-2 py-1 h-8 text-[12px] font-medium text-zinc-300
                 hover:bg-[color:var(--bg-hover)] rounded-md transition-colors whitespace-nowrap
                 disabled:opacity-50 disabled:cursor-not-allowed"
          title="思考模式（仅影响本次请求）"
        >
          <svg class="w-3.5 h-3.5 text-zinc-400 shrink-0" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2">
            <path stroke-linecap="round" stroke-linejoin="round" d="M9.813 15.904L9 18.75l-.813-2.846a4.5 4.5 0 00-3.09-3.09L2.25 12l2.846-.813a4.5 4.5 0 003.09-3.09L9 5.25l.813 2.846a4.5 4.5 0 003.09 3.09L15.75 12l-2.846.813a4.5 4.5 0 00-3.09 3.09zM18.259 8.715L18 9.75l-.259-1.035a3.375 3.375 0 00-2.455-2.456L14.25 6l1.036-.259a3.375 3.375 0 002.455-2.456L18 2.25l.259 1.035a3.375 3.375 0 002.456 2.456L21.75 6l-1.035.259a3.375 3.375 0 00-2.456 2.456zM16.894 20.567L16.5 21.75l-.394-1.183a2.25 2.25 0 00-1.423-1.423L13.5 18.75l1.183-.394a2.25 2.25 0 001.423-1.423l.394-1.183.394 1.183a2.25 2.25 0 001.423 1.423l1.183.394-1.183.394a2.25 2.25 0 00-1.423 1.423z" />
          </svg>
          <span class="hidden sm:inline">{currentLabel()}</span>
          <svg class="sm:block w-3 h-3 text-zinc-500 shrink-0" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2.5">
            <path stroke-linecap="round" stroke-linejoin="round" d="M19 9l-7 7-7-7" />
          </svg>
        </button>

        <Show when={open()}>
          <div class="fixed inset-0 z-40" onClick={() => setOpen(false)} />
          <div
            class={`absolute left-0 z-50 min-w-[7rem] rounded-xl border border-[color:var(--border-default)]
                      bg-[color:var(--bg-surface)] shadow-xl shadow-black/40 py-1
                      ${(props.placement ?? 'top') === 'top' ? 'bottom-full mb-1' : 'top-full mt-1'}`}
          >
            <For each={options()}>
              {(opt) => (
                <button
                  type="button"
                  onClick={() => handleSelect(opt.value)}
                  class={`w-full px-3 py-1.5 text-left text-[12px] transition
                    ${props.value() === opt.value
                      ? 'bg-[color:var(--accent-soft)] text-[color:var(--accent)]'
                      : 'text-zinc-300 hover:bg-[color:var(--bg-hover)]'
                    }`}
                >
                  {opt.label}
                </button>
              )}
            </For>
          </div>
        </Show>
      </div>
    </Show>
  );
}
