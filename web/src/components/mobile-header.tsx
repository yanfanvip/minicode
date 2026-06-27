import { Show } from 'solid-js';
import { useMobileNav } from '../context/mobile-nav';

interface MobileHeaderProps {
  title?: string;
  subtitle?: string;
  trailing?: any;
  showMenu?: boolean;
  /** Hide title block — menu / trailing only (e.g. plan pages). */
  hideTitle?: boolean;
}

export default function MobileHeader(props: MobileHeaderProps) {
  const mobile = useMobileNav();

  return (
    <Show when={mobile.isMobile()}>
      <header
        class="app-header md:hidden h-12 px-3 flex items-center gap-2 border-b border-[color:var(--border-subtle)] bg-[color:var(--bg-surface)]/95 backdrop-blur-sm safe-top"
        style={{ background: 'linear-gradient(var(--tint), var(--tint)) rgba(17,17,20,0.92)' }}
      >
        <Show when={props.showMenu !== false}>
          <button
            type="button"
            onClick={() => mobile.toggleSidebar()}
            class="w-10 h-10 -ml-1 rounded-lg text-zinc-300 hover:text-zinc-100 hover:bg-[color:var(--bg-hover)] flex items-center justify-center transition shrink-0"
            aria-label="打开菜单"
          >
            <svg class="w-5 h-5" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2">
              <path stroke-linecap="round" stroke-linejoin="round" d="M4 6h16M4 12h16M4 18h16" />
            </svg>
          </button>
        </Show>
        <Show when={!props.hideTitle && props.title}>
          <div class="flex-1 min-w-0">
            <h1 class="text-[14px] font-semibold text-zinc-100 truncate">{props.title}</h1>
            <Show when={props.subtitle}>
              <p class="text-[11px] text-zinc-500 truncate">{props.subtitle}</p>
            </Show>
          </div>
        </Show>
        <Show when={props.hideTitle || !props.title}>
          <div class="flex-1 min-w-0" />
        </Show>
        <Show when={props.trailing}>
          <div class="shrink-0 flex items-center gap-1">{props.trailing}</div>
        </Show>
      </header>
    </Show>
  );
}
