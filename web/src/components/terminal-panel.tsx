import { createEffect, onCleanup, Show, createSignal } from 'solid-js';
import { useTerminal, useTerminalDirectory } from '../context/terminal';
import { connectTerminal } from '../lib/terminal-ws';
import { loadScript, loadStylesheet, vendorUrl } from '../lib/vendor';

type XtermTerminal = InstanceType<NonNullable<Window['Terminal']>>;
type XtermFitAddon = InstanceType<NonNullable<Window['FitAddon']>>;

async function loadXterm() {
  await Promise.all([
    loadStylesheet(vendorUrl('xterm/xterm.css')),
    loadScript(vendorUrl('xterm/xterm.min.js')),
    loadScript(vendorUrl('xterm/addon-fit.min.js')),
  ]);
  const TerminalRaw = window.Terminal as unknown;
  const FitAddonRaw = window.FitAddon as unknown;
  const Terminal = resolveVendorCtor(TerminalRaw, 'Terminal');
  const FitAddon = resolveVendorCtor(FitAddonRaw, 'FitAddon');
  if (!Terminal || !FitAddon) {
    throw new Error('xterm vendor scripts did not expose Terminal / FitAddon');
  }
  return { Terminal, FitAddon };
}

/** esbuild IIFE may expose `{ default: Ctor }` instead of the constructor itself. */
// eslint-disable-next-line @typescript-eslint/no-explicit-any
type AnyCtor = new (...args: any[]) => unknown;

function resolveVendorCtor(mod: unknown, name: string): AnyCtor | null {
  if (typeof mod === 'function') return mod as AnyCtor;
  if (mod && typeof mod === 'object') {
    const o = mod as Record<string, unknown>;
    if (typeof o.default === 'function') return o.default as AnyCtor;
    if (typeof o[name] === 'function') return o[name] as AnyCtor;
  }
  return null;
}

export default function TerminalPanel() {
  const terminal = useTerminal();
  const directory = useTerminalDirectory();
  let containerRef: HTMLDivElement | undefined;
  const [status, setStatus] = createSignal('');

  createEffect(() => {
    if (!terminal.visible()) return;
    const _key = terminal.sessionKey();
    const dir = directory();
    let disposed = false;
    let cleanup: (() => void) | null = null;

    void (async () => {
      if (!containerRef) return;
      const { Terminal, FitAddon } = await loadXterm();
      if (disposed || !containerRef) return;

      containerRef.innerHTML = '';
      const term = new Terminal({
        cursorBlink: true,
        fontSize: 13,
        fontFamily: 'Consolas, "Cascadia Mono", "Courier New", monospace',
        theme: {
          background: '#0d0d10',
          foreground: '#e4e4e7',
          cursor: '#60a5fa',
          selectionBackground: 'rgba(96, 165, 250, 0.3)',
        },
      }) as XtermTerminal;
      const fitAddon = new FitAddon() as XtermFitAddon;
      term.loadAddon(fitAddon);
      term.open(containerRef);

      const conn = connectTerminal(dir);
      setStatus('连接中…');

      const fitAndResize = () => {
        if (disposed || !containerRef) return;
        try {
          fitAddon.fit();
          const dims = fitAddon.proposeDimensions();
          if (dims) conn.resize(dims.cols, dims.rows);
        } catch { /* ignore */ }
      };

      const offData = conn.onData((data) => {
        term.write(data);
        setStatus('');
      });
      const offExit = conn.onExit((code) => {
        term.writeln(`\r\n\x1b[90m[进程已退出，代码 ${code}]\x1b[0m`);
        setStatus('');
      });
      const offError = conn.onError((msg) => {
        term.writeln(`\r\n\x1b[31m[${msg}]\x1b[0m`);
        setStatus(msg);
      });

      term.onData((data) => conn.sendInput(data));

      const resizeObserver = new ResizeObserver(() => fitAndResize());
      resizeObserver.observe(containerRef);
      requestAnimationFrame(() => {
        fitAndResize();
        setTimeout(fitAndResize, 100);
      });

      cleanup = () => {
        offData();
        offExit();
        offError();
        resizeObserver.disconnect();
        conn.close();
        term.dispose();
      };
    })().catch((err) => {
      console.error('terminal init failed:', err);
      setStatus('终端初始化失败');
    });

    onCleanup(() => {
      disposed = true;
      cleanup?.();
      cleanup = null;
    });
  });

  const startResize = (e: MouseEvent) => {
    e.preventDefault();
    const startY = e.clientY;
    const startH = terminal.height();
    const onMove = (ev: MouseEvent) => {
      const delta = startY - ev.clientY;
      terminal.setHeight(startH + delta);
    };
    const onUp = () => {
      document.removeEventListener('mousemove', onMove);
      document.removeEventListener('mouseup', onUp);
    };
    document.addEventListener('mousemove', onMove);
    document.addEventListener('mouseup', onUp);
  };

  return (
    <Show when={terminal.visible()}>
      <div
        class="terminal-panel shrink-0 flex flex-col border-t border-[color:var(--border-subtle)] bg-[#0d0d10]"
        style={{ height: `${terminal.height()}px` }}
      >
        <div
          class="terminal-resize-handle h-1 cursor-row-resize hover:bg-[color:var(--accent)]/40 active:bg-[color:var(--accent)]/60"
          onMouseDown={startResize}
          title="拖动调整高度"
        />
        <div class="flex items-center justify-between px-3 py-1.5 border-b border-[color:var(--border-subtle)] bg-[color:var(--bg-surface)]">
          <div class="flex items-center gap-2 text-xs text-zinc-400">
            <svg class="w-3.5 h-3.5" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2">
              <polyline points="4 17 10 11 4 5" />
              <line x1="12" y1="19" x2="20" y2="19" />
            </svg>
            <span class="font-medium text-zinc-300">控制台</span>
            <Show when={status()}>
              <span class="text-zinc-500">— {status()}</span>
            </Show>
          </div>
          <button
            type="button"
            class="p-1 rounded text-zinc-500 hover:text-zinc-200 hover:bg-[color:var(--bg-hover)]"
            title="关闭 (Ctrl+`)"
            onClick={() => terminal.close()}
          >
            <svg class="w-4 h-4" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2">
              <path stroke-linecap="round" stroke-linejoin="round" d="M6 18L18 6M6 6l12 12" />
            </svg>
          </button>
        </div>
        <div class="flex-1 min-h-0 p-1 terminal-xterm-host" ref={containerRef} />
      </div>
    </Show>
  );
}
