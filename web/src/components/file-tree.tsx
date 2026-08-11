import { For, Show, createSignal, createEffect, onCleanup, onMount } from 'solid-js';
import { useFileExplorer } from '../context/file-explorer';
import type { FileEntry } from '../api/client';

function isProtectedPath(path: string): boolean {
  return path === '.minicode' || path.startsWith('.minicode/');
}

function DirIcon() {
  return (
    <svg class="w-3.5 h-3.5 text-amber-400/80 shrink-0" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="1.8">
      <path stroke-linecap="round" stroke-linejoin="round" d="M3 7a2 2 0 012-2h4l2 2h8a2 2 0 012 2v8a2 2 0 01-2 2H5a2 2 0 01-2-2V7z" />
    </svg>
  );
}

function FileIcon() {
  return (
    <svg class="w-3.5 h-3.5 text-zinc-500 shrink-0" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="1.8">
      <path stroke-linecap="round" stroke-linejoin="round" d="M19.5 14.25v-2.625a3.375 3.375 0 00-3.375-3.375h-1.5A1.125 1.125 0 0113.5 7.125v-1.5a3.375 3.375 0 00-3.375-3.375H8.25m0 12.75h7.5m-7.5 3H12M10.5 2.25H5.625c-.621 0-1.125.504-1.125 1.125v17.25c0 .621.504 1.125 1.125 1.125h12.75c.621 0 1.125-.504 1.125-1.125V11.25a9 9 0 00-9-9z" />
    </svg>
  );
}

function LockIcon() {
  return (
    <svg class="w-3 h-3 text-zinc-600 shrink-0" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2">
      <path stroke-linecap="round" stroke-linejoin="round" d="M16.5 10.5V6.75a4.5 4.5 0 10-9 0v3.75m-.75 11.25h10.5a2.25 2.25 0 002.25-2.25v-6.75a2.25 2.25 0 00-2.25-2.25H6.75a2.25 2.25 0 00-2.25 2.25v6.75a2.25 2.25 0 002.25 2.25z" />
    </svg>
  );
}

function DirtyIndicator() {
  return (
    <span
      class="w-1.5 h-1.5 rounded-full bg-amber-400 shadow-[0_0_6px_rgba(251,191,36,0.75)] shrink-0"
      title="文件已修改"
      aria-label="文件已修改"
    />
  );
}

// ── Context menu ──

interface ContextMenuState {
  x: number;
  y: number;
  entry: FileEntry;
}

// ── Confirm dialog ──

interface ConfirmDialogProps {
  title: string;
  message: string;
  confirmLabel?: string;
  onConfirm: () => void;
  onCancel: () => void;
  danger?: boolean;
}

function ConfirmDialog(props: ConfirmDialogProps) {
  return (
    <div class="fixed inset-0 z-[300] flex items-center justify-center" onMouseDown={props.onCancel}>
      <div class="absolute inset-0 bg-black/50" />
      <div
        class="relative bg-[color:var(--bg-surface)] border border-[color:var(--border-subtle)] rounded-xl shadow-2xl p-5 w-[360px] max-w-[90vw]"
        onMouseDown={(e) => e.stopPropagation()}
      >
        <h3 class="text-[14px] font-medium text-zinc-200 mb-2">{props.title}</h3>
        <p class="text-[13px] text-zinc-400 mb-5 whitespace-pre-wrap">{props.message}</p>
        <div class="flex justify-end gap-2">
          <button
            type="button"
            onClick={props.onCancel}
            class="px-3 py-1.5 text-[13px] rounded-lg bg-[color:var(--bg-elevated)] text-zinc-300 hover:text-zinc-100 hover:bg-[color:var(--bg-hover)] transition"
          >
            取消
          </button>
          <button
            type="button"
            onClick={props.onConfirm}
            class={`px-3 py-1.5 text-[13px] font-medium rounded-lg transition ${
              props.danger
                ? 'bg-red-500/90 text-white hover:bg-red-500'
                : 'bg-[color:var(--accent)] text-white hover:opacity-90'
            }`}
          >
            {props.confirmLabel ?? '确认'}
          </button>
        </div>
      </div>
    </div>
  );
}

// ── Move dialog ──

interface MoveDialogProps {
  sourceName: string;
  sourcePath: string;
  onMove: (destination: string) => void;
  onCancel: () => void;
}

function MoveDialog(props: MoveDialogProps) {
  const [dest, setDest] = createSignal('');
  const parentPath = () => {
    const parts = props.sourcePath.split('/');
    parts.pop();
    return parts.join('/');
  };
  const initialDest = () => {
    const pp = parentPath();
    return pp ? `${pp}/${props.sourceName}` : props.sourceName;
  };

  createEffect(() => {
    setDest(initialDest());
  });

  return (
    <div class="fixed inset-0 z-[300] flex items-center justify-center" onMouseDown={props.onCancel}>
      <div class="absolute inset-0 bg-black/50" />
      <div
        class="relative bg-[color:var(--bg-surface)] border border-[color:var(--border-subtle)] rounded-xl shadow-2xl p-5 w-[420px] max-w-[90vw]"
        onMouseDown={(e) => e.stopPropagation()}
      >
        <h3 class="text-[14px] font-medium text-zinc-200 mb-1">移动文件</h3>
        <p class="text-[12px] text-zinc-500 mb-3">
          来源：<span class="font-mono text-zinc-400">{props.sourcePath}</span>
        </p>
        <label class="block text-[12px] text-zinc-400 mb-1">目标路径</label>
        <input
          type="text"
          value={dest()}
          onInput={(e) => setDest(e.currentTarget.value)}
          class="w-full text-[13px] font-mono px-3 py-2 rounded-lg bg-[color:var(--bg-elevated)] border border-[color:var(--border-subtle)] text-zinc-200 placeholder:text-zinc-600 focus:outline-none focus:border-[color:var(--accent)]/50"
          placeholder="目标相对路径"
        />
        <div class="flex justify-end gap-2 mt-4">
          <button
            type="button"
            onClick={props.onCancel}
            class="px-3 py-1.5 text-[13px] rounded-lg bg-[color:var(--bg-elevated)] text-zinc-300 hover:text-zinc-100 hover:bg-[color:var(--bg-hover)] transition"
          >
            取消
          </button>
          <button
            type="button"
            onClick={() => {
              const d = dest().trim();
              if (d && d !== props.sourcePath) props.onMove(d);
            }}
            disabled={!dest().trim() || dest().trim() === props.sourcePath}
            class="px-3 py-1.5 text-[13px] font-medium rounded-lg bg-[color:var(--accent)] text-white hover:opacity-90 transition disabled:opacity-40 disabled:cursor-not-allowed"
          >
            移动
          </button>
        </div>
      </div>
    </div>
  );
}

// ── Tree node ──

function TreeNode(props: { entry: FileEntry; depth: number; sidebarMode?: boolean; onContextMenu: (e: MouseEvent, entry: FileEntry) => void }) {
  const explorer = useFileExplorer();
  const path = () => props.entry.path;
  const isExpanded = () => explorer.expandedPaths().has(path());
  const isSelected = () => explorer.selectedPath() === path();
  const isDirty = () => explorer.dirtyPaths().has(path());
  const children = () => explorer.entriesCache().get(path()) || [];

  const handleClick = () => {
    if (props.entry.isDir) {
      if (props.entry.expandable) {
        void explorer.toggleExpand(path());
      }
    } else {
      if (props.sidebarMode) {
        explorer.selectPathForPreview(path());
      } else {
        explorer.selectPath(path());
      }
    }
  };

  const handleContextMenu = (e: MouseEvent) => {
    e.preventDefault();
    e.stopPropagation();
    props.onContextMenu(e, props.entry);
  };

  return (
    <div>
      <button
        type="button"
        onClick={handleClick}
        onContextMenu={handleContextMenu}
        class={`w-full flex items-center gap-1.5 py-1 pr-2 text-left text-[12px] rounded-md transition
          ${isSelected() ? 'bg-[color:var(--accent-soft)] text-[color:var(--accent)]' : 'text-zinc-300 hover:bg-[color:var(--bg-hover)]'}
        `}
        style={{ 'padding-left': `${props.depth * 12 + 8}px` }}
      >
        <Show when={props.entry.isDir} fallback={<FileIcon />}>
          <span class="w-3.5 flex items-center justify-center shrink-0 text-zinc-500">
            <Show when={props.entry.expandable} fallback={<DirIcon />}>
              <svg class={`w-3 h-3 transition-transform ${isExpanded() ? 'rotate-90' : ''}`} fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2">
                <path stroke-linecap="round" stroke-linejoin="round" d="M9 5l7 7-7 7" />
              </svg>
            </Show>
          </span>
          <DirIcon />
        </Show>
        <Show when={!props.entry.isDir && isDirty()}>
          <DirtyIndicator />
        </Show>
        <span class="truncate flex-1">{props.entry.name}</span>
        <Show when={isProtectedPath(path())}>
          <LockIcon />
        </Show>
      </button>
      <Show when={props.entry.isDir && isExpanded() && props.entry.expandable}>
        <For each={children()}>
          {(child) => <TreeNode entry={child} depth={props.depth + 1} sidebarMode={props.sidebarMode} onContextMenu={props.onContextMenu} />}
        </For>
      </Show>
    </div>
  );
}

// ── File tree ──

interface FileTreeProps {
  compact?: boolean;
  /** Open preview in a separate slide panel when a file is selected */
  sidebarMode?: boolean;
}

export default function FileTree(props: FileTreeProps) {
  const explorer = useFileExplorer();
  const [search, setSearch] = createSignal('');
  const [refreshing, setRefreshing] = createSignal(false);
  let searchTimer: ReturnType<typeof setTimeout> | undefined;

  // Context menu state
  const [ctxMenu, setCtxMenu] = createSignal<ContextMenuState | null>(null);
  // Delete confirmation
  const [deleteTarget, setDeleteTarget] = createSignal<FileEntry | null>(null);
  // Move dialog
  const [moveTarget, setMoveTarget] = createSignal<FileEntry | null>(null);

  onMount(() => {
    void explorer.loadRoot();
  });

  // Close context menu on outside click
  createEffect(() => {
    if (!ctxMenu()) return;
    const handler = () => setCtxMenu(null);
    document.addEventListener('click', handler);
    document.addEventListener('contextmenu', handler);
    onCleanup(() => {
      document.removeEventListener('click', handler);
      document.removeEventListener('contextmenu', handler);
    });
  });

  const handleRefresh = async () => {
    setRefreshing(true);
    try {
      explorer.clearCache();
      await explorer.loadRoot();
      const selectedPath = explorer.selectedPath();
      if (selectedPath) {
        const parts = selectedPath.split('/');
        let acc = '';
        for (let i = 0; i < parts.length - 1; i++) {
          acc = acc ? `${acc}/${parts[i]}` : parts[i];
          if (acc) {
            await explorer.toggleExpand(acc);
          }
        }
      }
    } finally {
      setRefreshing(false);
    }
  };

  const handleSearchInput = (value: string) => {
    setSearch(value);
    if (searchTimer) clearTimeout(searchTimer);
    searchTimer = setTimeout(() => {
      if (value.trim()) {
        void explorer.runSearch(value.trim());
      } else {
        explorer.clearSearch();
      }
    }, 300);
  };

  const rootEntries = () => explorer.entriesCache().get('') || [];
  const results = () => explorer.searchResults();

  const handleContextMenu = (e: MouseEvent, entry: FileEntry) => {
    setCtxMenu({ x: e.clientX, y: e.clientY, entry });
  };

  const handleDelete = (entry: FileEntry) => {
    setCtxMenu(null);
    setDeleteTarget(entry);
  };

  const confirmDelete = async () => {
    const target = deleteTarget();
    if (!target) return;
    try {
      await explorer.deleteEntry(target.path);
    } catch {
      // error is set in context
    }
    setDeleteTarget(null);
  };

  const handleMove = (entry: FileEntry) => {
    setCtxMenu(null);
    setMoveTarget(entry);
  };

  const confirmMove = async (dest: string) => {
    const target = moveTarget();
    if (!target) return;
    try {
      await explorer.moveEntry(target.path, dest);
    } catch {
      // error is set in context
    }
    setMoveTarget(null);
  };

  return (
    <div class={`flex flex-col h-full min-h-0 ${props.compact ? '' : ''}`}>
      <div class="shrink-0 p-2 border-b border-[color:var(--border-subtle)] flex items-center gap-2">
        <input
          type="search"
          placeholder="搜索文件名…"
          value={search()}
          onInput={(e) => handleSearchInput(e.currentTarget.value)}
          class="flex-1 text-[12px] px-2.5 py-1.5 rounded-md bg-[color:var(--bg-elevated)] border border-[color:var(--border-subtle)] text-zinc-200 placeholder:text-zinc-600 focus:outline-none focus:border-[color:var(--accent)]/50"
        />
        <button
          type="button"
          onClick={handleRefresh}
          disabled={refreshing()}
          title="刷新文件树"
          class={`w-8 h-8 rounded-md flex items-center justify-center transition shrink-0
            ${refreshing()
              ? 'text-zinc-600 cursor-not-allowed'
              : 'text-zinc-400 hover:text-zinc-200 hover:bg-[color:var(--bg-hover)]'
            }`}
        >
          <svg
            class={`w-4 h-4 ${refreshing() ? 'animate-spin' : ''}`}
            fill="none"
            viewBox="0 0 24 24"
            stroke="currentColor"
            stroke-width="2"
          >
            <path
              stroke-linecap="round"
              stroke-linejoin="round"
              d="M4 4v5h.582m15.356 2A8.001 8.001 0 004.582 9m0 0H9m11 11v-5h-.581m0 0a8.003 8.003 0 01-15.357-2m15.357 2H15"
            />
          </svg>
        </button>
      </div>

      <div class="flex-1 overflow-y-auto py-1">
        <Show when={explorer.loadingEntries() && rootEntries().length === 0}>
          <p class="text-[12px] text-zinc-500 px-3 py-4">加载中…</p>
        </Show>

        <Show when={results() !== null}>
          <Show
            when={(results() || []).length > 0}
            fallback={<p class="text-[12px] text-zinc-500 px-3 py-4">无匹配文件</p>}
          >
            <For each={results()!}>
              {(entry) => (
                <button
                  type="button"
                  onClick={() => {
                    if (props.sidebarMode) {
                      explorer.selectPathForPreview(entry.path);
                    } else {
                      explorer.selectPath(entry.path);
                    }
                  }}
                  onContextMenu={(e) => handleContextMenu(e, entry)}
                  class={`w-full flex items-center gap-1.5 px-3 py-1.5 text-left text-[12px] hover:bg-[color:var(--bg-hover)] transition
                    ${explorer.selectedPath() === entry.path ? 'bg-[color:var(--accent-soft)] text-[color:var(--accent)]' : 'text-zinc-300'}
                  `}
                >
                  <FileIcon />
                  <Show when={explorer.dirtyPaths().has(entry.path)}>
                    <DirtyIndicator />
                  </Show>
                  <span class="truncate font-mono">{entry.path}</span>
                </button>
              )}
            </For>
          </Show>
        </Show>

        <Show when={results() === null}>
          <For each={rootEntries()}>
            {(entry) => <TreeNode entry={entry} depth={0} sidebarMode={props.sidebarMode} onContextMenu={handleContextMenu} />}
          </For>
        </Show>
      </div>

      {/* Context menu */}
      <Show when={ctxMenu()}>
        <div
          class="fixed z-[250] bg-[color:var(--bg-surface)] border border-[color:var(--border-subtle)] rounded-lg shadow-xl py-1 min-w-[140px]"
          style={{ left: `${ctxMenu()!.x}px`, top: `${ctxMenu()!.y}px` }}
        >
          <Show when={!isProtectedPath(ctxMenu()!.entry.path)}>
            <button
              type="button"
              onClick={() => handleMove(ctxMenu()!.entry)}
              class="w-full px-3 py-1.5 text-[12px] text-left text-zinc-300 hover:bg-[color:var(--bg-hover)] flex items-center gap-2 transition"
            >
              <svg class="w-3.5 h-3.5 shrink-0" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2">
                <path stroke-linecap="round" stroke-linejoin="round" d="M7.5 21L3 16.5m0 0L7.5 12M3 16.5h13.5m0-13.5L21 7.5m0 0L16.5 12M21 7.5H7.5" />
              </svg>
              移动
            </button>
            <button
              type="button"
              onClick={() => handleDelete(ctxMenu()!.entry)}
              class="w-full px-3 py-1.5 text-[12px] text-left text-red-400 hover:bg-red-500/10 flex items-center gap-2 transition"
            >
              <svg class="w-3.5 h-3.5 shrink-0" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2">
                <path stroke-linecap="round" stroke-linejoin="round" d="M14.74 9l-.346 9m-4.788 0L9.26 9m9.968-3.21c.342.052.682.107 1.022.166m-1.022-.165L18.16 19.673a2.25 2.25 0 01-2.244 2.077H8.084a2.25 2.25 0 01-2.244-2.077L4.772 5.79m14.456 0a48.108 48.108 0 00-3.478-.397m-12 .562c.34-.059.68-.114 1.022-.165m0 0a48.11 48.11 0 013.478-.397m7.5 0v-.916c0-1.18-.91-2.164-2.09-2.201a51.964 51.964 0 00-3.32 0c-1.18.037-2.09 1.022-2.09 2.201v.916m7.5 0a48.667 48.667 0 00-7.5 0" />
              </svg>
              删除
            </button>
          </Show>
        </div>
      </Show>

      {/* Delete confirmation dialog */}
      <Show when={deleteTarget()}>
        <ConfirmDialog
          title="确认删除"
          message={`确定要删除${deleteTarget()!.isDir ? '文件夹' : '文件'} "${deleteTarget()!.name}" 吗？\n路径：${deleteTarget()!.path}\n\n此操作不可撤销。`}
          confirmLabel="删除"
          danger
          onConfirm={confirmDelete}
          onCancel={() => setDeleteTarget(null)}
        />
      </Show>

      {/* Move dialog */}
      <Show when={moveTarget()}>
        <MoveDialog
          sourceName={moveTarget()!.name}
          sourcePath={moveTarget()!.path}
          onMove={confirmMove}
          onCancel={() => setMoveTarget(null)}
        />
      </Show>

      {/* Error display */}
      <Show when={explorer.error()}>
        <div class="shrink-0 mx-2 mb-2 px-3 py-2 rounded-lg bg-red-500/10 border border-red-500/20 text-[12px] text-red-400">
          {explorer.error()}
          <button
            type="button"
            onClick={() => explorer.clearError()}
            class="ml-2 underline hover:text-red-300"
          >
            关闭
          </button>
        </div>
      </Show>
    </div>
  );
}
