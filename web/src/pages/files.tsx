import { onMount, Show } from 'solid-js';
import { useSearchParams } from '@solidjs/router';
import SessionSidebar from '../components/session-sidebar';
import MobileHeader from '../components/mobile-header';
import FileExplorerLayout from '../components/file-explorer-layout';
import { useFileExplorer } from '../context/file-explorer';
import { useServer } from '../context/server';

export default function FilesPage() {
  const explorer = useFileExplorer();
  const server = useServer();
  const [searchParams] = useSearchParams();

  onMount(() => {
    const p = searchParams.path;
    const path = typeof p === 'string' ? p : Array.isArray(p) ? p[0] : undefined;
    if (path) {
      explorer.selectPath(path);
      const parts = path.split('/');
      let acc = '';
      const expanded = new Set(['']);
      for (let i = 0; i < parts.length - 1; i++) {
        acc = acc ? `${acc}/${parts[i]}` : parts[i];
        expanded.add(acc);
      }
      // expand parent dirs for deep link
      void (async () => {
        for (const dir of expanded) {
          if (dir) await explorer.toggleExpand(dir);
        }
      })();
    }
  });

  return (
    <div class="app-page">
      <SessionSidebar />
      <div class="app-main flex flex-col min-h-0 bg-[color:var(--bg-base)]">
        <MobileHeader title="文件浏览" />
        <header class="hidden md:flex shrink-0 h-12 items-center px-4 border-b border-[color:var(--border-subtle)] gap-2">
          <svg class="w-4 h-4 text-zinc-500 shrink-0" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="1.8">
            <path stroke-linecap="round" stroke-linejoin="round" d="M3 7a2 2 0 012-2h4l2 2h8a2 2 0 012 2v8a2 2 0 01-2 2H5a2 2 0 01-2-2V7z" />
          </svg>
          <h1 class="text-[13px] font-medium text-zinc-100">文件浏览</h1>
          <Show when={server.directory()}>
            <span class="text-[11px] text-zinc-500 font-mono truncate ml-2">{server.directory()}</span>
          </Show>
        </header>
        <div class="flex-1 min-h-0">
          <FileExplorerLayout />
        </div>
      </div>
    </div>
  );
}
