import { Show, type JSX } from 'solid-js';

interface FileSlidePanelProps {
  open: () => boolean;
  onClose: () => void;
  title: string;
  zIndex?: number;
  /** When true, children provide their own header */
  hideHeader?: boolean;
  /** When false, no dimmed backdrop */
  backdrop?: () => boolean;
  /** Optional extra classes for the panel (e.g. width overrides) */
  panelClass?: string;
  children: JSX.Element;
}

export default function FileSlidePanel(props: FileSlidePanelProps) {
  const z = () => props.zIndex ?? 201;
  const showBackdrop = () => props.backdrop?.() ?? true;

  return (
    <Show when={props.open()}>
      <Show when={showBackdrop()}>
        <div
          class="fixed inset-0 bg-black/40 backdrop-blur-[1px]"
          style={{ 'z-index': z() - 1 }}
          onClick={props.onClose}
          aria-hidden="true"
        />
      </Show>
      <aside
        role="dialog"
        aria-label={props.title}
        class={`fixed inset-0 md:inset-y-0 md:left-auto md:right-0 flex flex-col min-h-0 min-w-0 max-w-full overflow-x-hidden
               w-full md:w-[30vw] border-l border-[color:var(--border-subtle)]
               bg-[color:var(--bg-surface)] shadow-2xl animate-slide-in-right ${props.panelClass ?? ''}`}
        style={{ 'z-index': z() }}
      >
        <Show when={!props.hideHeader}>
          <header class="shrink-0 flex items-center justify-between px-3 h-11 border-b border-[color:var(--border-subtle)] safe-top">
            <h3 class="text-[13px] font-semibold text-zinc-100 truncate">{props.title}</h3>
            <button
              type="button"
              onClick={props.onClose}
              class="w-7 h-7 shrink-0 flex items-center justify-center rounded-md text-zinc-500 hover:text-zinc-200 hover:bg-[color:var(--bg-hover)] transition"
              title="关闭"
              aria-label="关闭"
            >
              <svg class="w-4 h-4" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2">
                <path stroke-linecap="round" stroke-linejoin="round" d="M6 18L18 6M6 6l12 12" />
              </svg>
            </button>
          </header>
        </Show>
        <div class="flex-1 min-h-0 flex flex-col safe-bottom">
          {props.children}
        </div>
      </aside>
    </Show>
  );
}
