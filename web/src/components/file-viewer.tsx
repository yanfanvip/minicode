import { Show, onCleanup, onMount } from 'solid-js';
import { useFileExplorer } from '../context/file-explorer';
import MonacoViewer from './monaco-viewer';

interface FileViewerProps {
  showClose?: boolean;
  onClose?: () => void;
}

function formatSize(bytes: number): string {
  if (bytes < 1024) return `${bytes} B`;
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`;
  return `${(bytes / (1024 * 1024)).toFixed(1)} MB`;
}

const MAX_PREVIEW_LABEL = '5 MB';

export default function FileViewer(props: FileViewerProps) {
  const explorer = useFileExplorer();

  const c = () => explorer.content();
  const path = () => explorer.selectedPath();

  onMount(() => {
    const handleKeyDown = (event: KeyboardEvent) => {
      if (!(event.ctrlKey || event.metaKey) || event.key.toLowerCase() !== 's') return;
      if (!explorer.isDirty()) return;
      event.preventDefault();
      void explorer.saveContent();
    };
    window.addEventListener('keydown', handleKeyDown);
    onCleanup(() => window.removeEventListener('keydown', handleKeyDown));
  });

  return (
    <div class="flex flex-col h-full min-h-0 bg-[color:var(--bg-base)]">
      <Show
        when={path()}
        fallback={
          <div class="flex-1 flex items-center justify-center text-[13px] text-zinc-500 px-6 text-center">
            选择左侧文件以预览内容
          </div>
        }
      >
        <header class="shrink-0 flex items-center justify-between gap-2 px-3 py-2 border-b border-[color:var(--border-subtle)] bg-[color:var(--bg-surface)]">
          <div class="flex items-center gap-2 min-w-0 flex-1">
            <Show when={explorer.isDirty()}>
              <span
                class="w-2 h-2 rounded-full bg-amber-400 shadow-[0_0_8px_rgba(251,191,36,0.75)] shrink-0"
                title="文件已修改"
                aria-label="文件已修改"
              />
            </Show>
            <span class="text-[12px] font-mono text-zinc-300 truncate" title={path()!}>
              {path()}
            </span>
            <Show when={explorer.contentStale()}>
              <span class="shrink-0 text-[10px] px-1.5 py-0.5 rounded bg-emerald-400/15 text-emerald-400 border border-emerald-400/25">
                已更新
              </span>
            </Show>
          </div>
          <div class="flex items-center gap-0.5 shrink-0">
            <Show when={explorer.isDirty()}>
              <button
                type="button"
                onClick={() => void explorer.saveContent()}
                disabled={explorer.savingContent()}
                title="保存 (Ctrl+S)"
                aria-label="保存"
                class="w-7 h-7 flex items-center justify-center rounded-md text-amber-300 hover:text-amber-200 hover:bg-amber-400/10 transition disabled:opacity-50"
              >
                <svg
                  class={`w-4 h-4 ${explorer.savingContent() ? 'animate-pulse' : ''}`}
                  fill="none"
                  viewBox="0 0 24 24"
                  stroke="currentColor"
                  stroke-width="1.8"
                >
                  <path stroke-linecap="round" stroke-linejoin="round" d="M4.5 4.5h12l3 3v12h-15v-15z" />
                  <path stroke-linecap="round" stroke-linejoin="round" d="M8 4.5v5h8v-5M8 19.5v-6h8v6" />
                </svg>
              </button>
            </Show>
            <button
              type="button"
              onClick={() => void explorer.refreshContent()}
              disabled={explorer.loadingContent()}
              title="刷新"
              aria-label="刷新"
              class="w-7 h-7 flex items-center justify-center rounded-md text-zinc-500 hover:text-zinc-200 hover:bg-[color:var(--bg-hover)] transition disabled:opacity-50"
            >
              <svg
                class={`w-4 h-4 ${explorer.loadingContent() ? 'animate-spin' : ''}`}
                fill="none"
                viewBox="0 0 24 24"
                stroke="currentColor"
                stroke-width="1.8"
              >
                <path stroke-linecap="round" stroke-linejoin="round" d="M16.023 9.348h4.992v-.001M2.985 19.644v-4.992m0 0h4.992m-4.993 0l3.181 3.183a8.25 8.25 0 0013.803-3.7M4.031 9.865a8.25 8.25 0 0113.803-3.7l3.181 3.182m0-4.991v4.99" />
              </svg>
            </button>
            <Show when={props.showClose && props.onClose}>
              <button
                type="button"
                onClick={props.onClose}
                title="关闭预览"
                aria-label="关闭预览"
                class="w-7 h-7 flex items-center justify-center rounded-md text-zinc-500 hover:text-zinc-200 hover:bg-[color:var(--bg-hover)] transition"
              >
                <svg class="w-4 h-4" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2">
                  <path stroke-linecap="round" stroke-linejoin="round" d="M6 18L18 6M6 6l12 12" />
                </svg>
              </button>
            </Show>
          </div>
        </header>

        <Show when={explorer.loadingContent() && !c()}>
          <div class="flex-1 flex items-center justify-center text-[13px] text-zinc-500">加载中…</div>
        </Show>

        <Show when={c()?.binary}>
          <div class="flex-1 flex flex-col items-center justify-center gap-2 text-[13px] text-zinc-400 px-6 text-center">
            <p>二进制文件，无法预览</p>
            <p class="text-[12px] text-zinc-600">大小：{formatSize(c()!.size)}</p>
          </div>
        </Show>

        <Show when={c() && !c()!.binary && c()!.tooLarge}>
          <div class="flex-1 flex flex-col items-center justify-center gap-2 text-[13px] text-zinc-400 px-6 text-center">
            <p>文件超过 {MAX_PREVIEW_LABEL}，无法预览</p>
            <p class="text-[12px] text-zinc-600">大小：{formatSize(c()!.size)}</p>
          </div>
        </Show>

        <Show when={c() && !c()!.binary && !c()!.tooLarge && c()!.needsConfirm}>
          <div class="flex-1 flex flex-col items-center justify-center gap-4 text-[13px] text-zinc-400 px-6 text-center">
            <div class="space-y-1">
              <p>该文件超过 1 MB</p>
              <p class="text-[12px] text-zinc-600">大小：{formatSize(c()!.size)}</p>
              <p class="text-[12px] text-zinc-500">加载大文件可能影响性能，是否继续预览？</p>
            </div>
            <button
              type="button"
              onClick={() => void explorer.confirmPreview()}
              disabled={explorer.loadingContent()}
              class="px-4 py-2 text-[13px] font-medium rounded-lg bg-[color:var(--accent)] text-white hover:opacity-90 transition disabled:opacity-50"
            >
              确认预览
            </button>
          </div>
        </Show>

        <Show when={c() && !c()!.binary && !c()!.tooLarge && !c()!.needsConfirm}>
          <div class="flex-1 min-h-0 flex flex-col">
            <MonacoViewer
              value={explorer.editorValue()}
              language={c()!.language}
              path={c()!.path}
              readOnly={false}
              onChange={explorer.updateDraft}
              onSave={() => void explorer.saveContent()}
            />
          </div>
        </Show>
      </Show>

      <Show when={explorer.error()}>
        <div class="shrink-0 px-3 py-2 text-[12px] text-red-400 border-t border-red-400/20 bg-red-400/5">
          {explorer.error()}
        </div>
      </Show>
    </div>
  );
}
