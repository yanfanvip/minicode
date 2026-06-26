import { createSignal, For, Show } from 'solid-js';
import { SESSION_MODES, type SessionMode } from '../lib/session-mode';

interface ModeSelectorProps {
  selectedMode: () => SessionMode;
  onSelect: (mode: SessionMode) => void;
  disabled?: () => boolean;
  placement?: 'top' | 'bottom';
}

const MODE_ICON: Record<SessionMode, string> = {
  chat: 'M8 12h.01M12 12h.01M16 12h.01M21 12c0 4.418-4.03 8-9 8a9.863 9.863 0 01-4.255-.949L3 20l1.395-3.72C3.512 15.042 3 13.574 3 12c0-4.418 4.03-8 9-8s9 3.582 9 8z',
  plan: 'M9 5H7a2 2 0 00-2 2v12a2 2 0 002 2h10a2 2 0 002-2V7a2 2 0 00-2-2h-2M9 5a2 2 0 002 2h2a2 2 0 002-2M9 5a2 2 0 012-2h2a2 2 0 012 2m-3 7h3m-3 4h3m-6-4h.01M9 16h.01',
  build: 'M13 10V3L4 14h7v7l9-11h-7z',
};

export default function ModeSelector(props: ModeSelectorProps) {
  const [open, setOpen] = createSignal(false);

  const current = () => SESSION_MODES.find((m) => m.id === props.selectedMode()) ?? SESSION_MODES[2];

  const handleSelect = (mode: SessionMode) => {
    props.onSelect(mode);
    setOpen(false);
  };

  return (
    <div class="relative">
      <button
        type="button"
        disabled={props.disabled?.()}
        onClick={() => !props.disabled?.() && setOpen(!open())}
        class="flex items-center gap-1.5 px-2 py-1 h-8 text-[12px] font-medium text-zinc-300
               hover:bg-[color:var(--bg-hover)] rounded-md transition-colors whitespace-nowrap
               disabled:opacity-50 disabled:cursor-not-allowed"
        title={current().description}
      >
        <svg class="w-3.5 h-3.5 text-zinc-400 shrink-0" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2">
          <path stroke-linecap="round" stroke-linejoin="round" d={MODE_ICON[props.selectedMode()]} />
        </svg>
        <span>{current().label}</span>
        <svg class="w-3 h-3 text-zinc-500 shrink-0" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2.5">
          <path stroke-linecap="round" stroke-linejoin="round" d="M19 9l-7 7-7-7" />
        </svg>
      </button>

      <Show when={open()}>
        <div
          class="fixed inset-0 z-40"
          onClick={() => setOpen(false)}
        />
        <div
          class={`absolute left-0 z-50 w-56 rounded-xl border border-[color:var(--border-default)]
                    bg-[color:var(--bg-surface)] shadow-xl shadow-black/40 py-1
                    ${(props.placement ?? 'top') === 'top' ? 'bottom-full mb-1' : 'top-full mt-1'}`}
        >
          <For each={SESSION_MODES}>
            {(mode) => (
              <button
                type="button"
                onClick={() => handleSelect(mode.id)}
                class={`w-full flex items-start gap-2.5 px-3 py-2 text-left transition
                  ${props.selectedMode() === mode.id
                    ? 'bg-[color:var(--accent-soft)] text-[color:var(--accent)]'
                    : 'text-zinc-300 hover:bg-[color:var(--bg-hover)]'
                  }`}
              >
                <svg class="w-4 h-4 mt-0.5 shrink-0 opacity-70" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2">
                  <path stroke-linecap="round" stroke-linejoin="round" d={MODE_ICON[mode.id]} />
                </svg>
                <div class="min-w-0">
                  <div class="text-[12px] font-medium">{mode.label}</div>
                  <div class="text-[10.5px] text-zinc-500 leading-snug mt-0.5">{mode.description}</div>
                </div>
              </button>
            )}
          </For>
        </div>
      </Show>
    </div>
  );
}
