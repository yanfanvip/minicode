import { createSignal, For, Show, onCleanup, onMount } from 'solid-js';
import { useNavigate } from '@solidjs/router';
import { useNote } from '../context/note';
import SessionSidebar from '../components/session-sidebar';
import MobileHeader from '../components/mobile-header';
import Pagination from '../components/pagination';
import type { Note } from '../api/client';

function formatTime(ts: number): string {
  const d = new Date(ts);
  const now = new Date();
  const diffMs = now.getTime() - d.getTime();
  const diffMin = Math.floor(diffMs / 60000);
  if (diffMin < 1) return '刚刚';
  if (diffMin < 60) return `${diffMin} 分钟前`;
  const diffHr = Math.floor(diffMin / 60);
  if (diffHr < 24) return `${diffHr} 小时前`;
  const diffDay = Math.floor(diffHr / 24);
  if (diffDay < 30) return `${diffDay} 天前`;
  return d.toLocaleDateString('zh-CN', { month: 'short', day: 'numeric', year: 'numeric' });
}

function plainPreview(content: string, maxLines = 2): string {
  const lines = content
    .split('\n')
    .map((l) => l.trim())
    .filter((l) => l && !l.startsWith('```') && !l.startsWith('**文档:**') && !l.startsWith('**路径:**'))
    .map((l) => l.replace(/^#{1,6}\s+/, '').replace(/^\*\*[^*]+\*\*:\s*/, ''))
    .slice(0, maxLines);
  return lines.join(' · ');
}

function NoteCard(props: { note: Note; onDelete: (e: MouseEvent) => void; onClick: () => void }) {
  const n = () => props.note;
  const preview = () => plainPreview(n().content, 2);

  return (
    <div
      onClick={props.onClick}
      class="group flex flex-row items-stretch border border-[color:var(--border-subtle)] rounded-md overflow-hidden cursor-pointer
             hover:border-[color:var(--border-default)] transition-colors bg-[color:var(--bg-surface)] min-h-[88px]"
    >
      <div class="flex-1 min-w-0 flex flex-col justify-center px-4 py-3 gap-1">
        <div class="flex items-center gap-2 min-w-0">
          <h3 class="text-[13px] font-semibold text-zinc-100 truncate flex-1 min-w-0">
            {n().title || '未命名笔记'}
          </h3>
          <Show when={n().status === 'generating'}>
            <span class="shrink-0 flex items-center gap-1 text-[10px] text-amber-400">
              <span class="w-1.5 h-1.5 rounded-full bg-amber-400 animate-pulse" />
              生成中
            </span>
          </Show>
          <Show when={n().status === 'error'}>
            <span class="shrink-0 text-[10px] text-red-400">错误</span>
          </Show>
        </div>

        <Show when={n().status === 'generating' && !n().content}>
          <p class="text-[11px] text-amber-400/80 italic">正在生成笔记…</p>
        </Show>

        <Show when={n().content}>
          <p class="text-[11px] text-zinc-500 line-clamp-2 leading-relaxed">{preview() || '暂无预览'}</p>
        </Show>

        <Show when={n().status === 'error' && !n().content}>
          <p class="text-[11px] text-red-400/70 italic">生成失败</p>
        </Show>
      </div>

      <div class="shrink-0 flex flex-col items-end justify-between px-3 py-3 border-l border-[color:var(--border-subtle)] bg-[color:var(--bg-base)]/30 min-w-[88px]">
        <div class="flex items-center gap-1.5">
          <Show when={n().source === 'index'}>
            <span class="text-[10px] text-sky-400/90 bg-sky-500/10 px-1.5 py-0.5 rounded border border-sky-500/20">
              索引
            </span>
          </Show>
          <Show when={(n().version ?? 0) > 0}>
            <span class="text-[10px] text-zinc-500 font-mono">v{n().version}</span>
          </Show>
        </div>

        <span class="text-[10px] text-zinc-600 mt-auto">{formatTime(n().updatedAt)}</span>

        <button
          onClick={(e) => { e.stopPropagation(); props.onDelete(e); }}
          class="w-6 h-6 rounded flex items-center justify-center mt-1
                 opacity-0 group-hover:opacity-100
                 text-zinc-600 hover:text-red-400 hover:bg-red-500/10 transition"
          title="删除笔记"
        >
          <svg class="w-3.5 h-3.5" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2">
            <path stroke-linecap="round" stroke-linejoin="round" d="M19 7l-.867 12.142A2 2 0 0116.138 21H7.862a2 2 0 01-1.995-1.858L5 7m5 4v6m4-6v6M1 7h22M10 7V4a1 1 0 011-1h2a1 1 0 011 1v3" />
          </svg>
        </button>
      </div>
    </div>
  );
}

export default function NotesPage() {
  const noteCtx = useNote();
  const navigate = useNavigate();
  const [search, setSearch] = createSignal('');
  const [creatingManual, setCreatingManual] = createSignal(false);
  let searchTimer: ReturnType<typeof setTimeout> | undefined;

  onMount(() => {
    setSearch(noteCtx.query());
    void noteCtx.refresh();
  });

  onCleanup(() => {
    if (searchTimer) clearTimeout(searchTimer);
  });

  const handleSearchInput = (value: string) => {
    setSearch(value);
    if (searchTimer) clearTimeout(searchTimer);
    searchTimer = setTimeout(() => {
      void noteCtx.setQuery(value.trim());
    }, 300);
  };

  const handleDelete = async (e: MouseEvent, id: string) => {
    e.stopPropagation();
    if (!confirm('确定删除此笔记？此操作无法撤销。')) return;
    await noteCtx.deleteNote(id);
  };

  const handleNewNote = async () => {
    if (creatingManual()) return;
    setCreatingManual(true);
    try {
      const n = await noteCtx.createManualNote();
      navigate(`/notes/${n.id}`);
    } catch (e) {
      console.error('create manual note failed:', e);
    } finally {
      setCreatingManual(false);
    }
  };

  return (
    <div class="app-page">
      <SessionSidebar />

      <div class="app-main overflow-hidden relative bg-[color:var(--bg-base)] flex flex-col min-h-0 min-w-0">
        <MobileHeader
          title="项目笔记"
          trailing={
            <button
              onClick={handleNewNote}
              disabled={creatingManual()}
              class="h-8 px-2.5 flex items-center gap-1 rounded-md text-[12px] font-medium
                     bg-[color:var(--accent)] text-white disabled:opacity-50 hover:opacity-90 transition md:hidden"
            >
              新建
            </button>
          }
        />

        <div class="md:hidden shrink-0 px-3 py-2 border-b border-[color:var(--border-subtle)]">
          <div class="relative">
            <svg class="w-3.5 h-3.5 text-zinc-500 absolute left-2.5 top-1/2 -translate-y-1/2 pointer-events-none" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2">
              <path stroke-linecap="round" stroke-linejoin="round" d="M21 21l-4.35-4.35M17 10a7 7 0 11-14 0 7 7 0 0114 0z" />
            </svg>
            <input
              type="text"
              value={search()}
              onInput={(e) => handleSearchInput(e.currentTarget.value)}
              placeholder="搜索笔记…"
              class="h-9 w-full pl-8 pr-3 bg-[color:var(--bg-surface)] border border-[color:var(--border-subtle)] rounded-lg
                     text-[13px] text-zinc-200 placeholder-zinc-600
                     focus:outline-none focus:border-[color:var(--border-default)] transition"
            />
          </div>
        </div>

        <div class="hidden md:flex shrink-0 border-b border-[color:var(--border-subtle)] px-6 py-4 items-center justify-between">
          <div>
            <h1 class="text-[15px] font-semibold text-zinc-100">项目笔记</h1>
            <p class="text-[11px] text-zinc-500 mt-0.5">
              {noteCtx.total() > 0
                ? `${noteCtx.total()} 条笔记`
                : '手动撰写笔记，或从对话中保存'}
            </p>
          </div>

          <div class="flex items-center gap-2">
            <button
              onClick={handleNewNote}
              disabled={creatingManual()}
              class="h-8 px-3 flex items-center gap-1.5 rounded-md text-[12px] font-medium
                     bg-[color:var(--accent)] text-white disabled:opacity-50 hover:opacity-90 transition"
            >
              <Show when={creatingManual()} fallback={
                <svg class="w-3.5 h-3.5" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2.5">
                  <path stroke-linecap="round" stroke-linejoin="round" d="M12 4v16m8-8H4" />
                </svg>
              }>
                <div class="w-3.5 h-3.5 border-2 border-white/60 border-t-transparent rounded-full animate-spin" />
              </Show>
              新建笔记
            </button>

            <div class="relative">
              <svg class="w-3.5 h-3.5 text-zinc-500 absolute left-2.5 top-1/2 -translate-y-1/2 pointer-events-none" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2">
                <path stroke-linecap="round" stroke-linejoin="round" d="M21 21l-4.35-4.35M17 10a7 7 0 11-14 0 7 7 0 0114 0z" />
              </svg>
              <input
                type="text"
                value={search()}
                onInput={(e) => handleSearchInput(e.currentTarget.value)}
                placeholder="搜索笔记…"
                class="h-8 w-48 pl-8 pr-3 bg-[color:var(--bg-surface)] border border-[color:var(--border-subtle)] rounded-md
                       text-[12px] text-zinc-200 placeholder-zinc-600
                       focus:outline-none focus:border-[color:var(--border-default)] transition"
              />
            </div>
          </div>
        </div>

        <div class="flex-1 overflow-y-auto overflow-x-hidden px-4 md:px-6 py-5 min-w-0 w-full">
          <Show when={noteCtx.notes().length === 0 && !noteCtx.loading()}>
            <div class="flex flex-col items-center justify-center h-64 text-center gap-3">
              <svg class="w-10 h-10 text-zinc-700" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="1.2">
                <path stroke-linecap="round" stroke-linejoin="round" d="M19.5 14.25v-2.625a3.375 3.375 0 00-3.375-3.375h-1.5A1.125 1.125 0 0113.5 7.125v-1.5a3.375 3.375 0 00-3.375-3.375H8.25m2.25 0H5.625c-.621 0-1.125.504-1.125 1.125v17.25c0 .621.504 1.125 1.125 1.125h12.75c.621 0 1.125-.504 1.125-1.125V11.25a9 9 0 00-9-9z" />
              </svg>
              <div>
                <p class="text-[13px] font-medium text-zinc-400">
                  {search() ? '没有匹配的笔记' : '暂无笔记'}
                </p>
                <Show when={!search()}>
                  <p class="text-[12px] text-zinc-600 mt-1">
                    点击 <span class="text-zinc-400 font-medium">新建笔记</span> 手动撰写，或将鼠标悬停在对话消息上并点击 <span class="text-zinc-400 font-medium">「保存到笔记」</span>
                  </p>
                </Show>
              </div>
            </div>
          </Show>

          <Show when={noteCtx.loading() && noteCtx.notes().length === 0}>
            <div class="flex flex-col items-center justify-center h-64 text-center gap-3">
              <div class="w-6 h-6 border-2 border-[color:var(--accent)] border-t-transparent rounded-full animate-spin" />
              <p class="text-[12px] text-zinc-500">正在加载笔记…</p>
            </div>
          </Show>

          <div class="grid grid-cols-1 md:grid-cols-2 xl:grid-cols-3 gap-3 w-full min-w-0">
            <For each={noteCtx.notes()}>
              {(n) => (
                <NoteCard
                  note={n}
                  onClick={() => navigate(`/notes/${n.id}`)}
                  onDelete={(e) => handleDelete(e, n.id)}
                />
              )}
            </For>
          </div>

          <Show when={noteCtx.total() > 0}>
            <div class="mt-5">
              <Pagination
                page={noteCtx.page()}
                pageSize={noteCtx.pageSize()}
                total={noteCtx.total()}
                loading={noteCtx.loading()}
                onPageChange={(page) => void noteCtx.setPage(page)}
                onPageSizeChange={(pageSize) => void noteCtx.setPageSize(pageSize)}
              />
            </div>
          </Show>
        </div>
      </div>
    </div>
  );
}
