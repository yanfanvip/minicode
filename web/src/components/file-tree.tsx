import { For, Show, createSignal, onMount } from 'solid-js';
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

function TreeNode(props: { entry: FileEntry; depth: number; sidebarMode?: boolean }) {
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

  return (
    <div>
      <button
        type="button"
        onClick={handleClick}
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
          {(child) => <TreeNode entry={child} depth={props.depth + 1} sidebarMode={props.sidebarMode} />}
        </For>
      </Show>
    </div>
  );
}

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

  onMount(() => {
    void explorer.loadRoot();
  });

  const handleRefresh = async () => {
    setRefreshing(true);
    try {
      // 清除当前缓存并重新加载
      explorer.clearCache();
      await explorer.loadRoot();
      
      // 如果当前有选中的路径,重新展开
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
            {(entry) => <TreeNode entry={entry} depth={0} sidebarMode={props.sidebarMode} />}
          </For>
        </Show>
      </div>
    </div>
  );
}
