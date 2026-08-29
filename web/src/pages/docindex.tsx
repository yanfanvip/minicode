import { createSignal, Show, For, createMemo, onCleanup } from 'solid-js';
import { useDocIndex } from '../context/docindex';
import { searchDocIndex, type DocSearchResult } from '../api/client';
import { useServer } from '../context/server';
import SessionSidebar from '../components/session-sidebar';
import MobileHeader from '../components/mobile-header';
import IndexProgressBar from '../components/index-progress-bar';

function docBasename(docPath: string): string {
  return docPath.split('/').pop() || docPath;
}

function formatDate(ms: number): string {
  if (!ms) return '';
  return new Date(ms).toLocaleDateString(undefined, { month: 'short', day: 'numeric' });
}

function scorePercent(score: number): string {
  // Normalize RRF score to a 0-100 visual percentage
  const pct = Math.min(100, Math.round(score * 800));
  return `${pct}%`;
}

function labelColor(label: string): string {
  const colors = [
    'text-violet-300 bg-violet-400/10 border-violet-400/25',
    'text-sky-300 bg-sky-400/10 border-sky-400/25',
    'text-emerald-300 bg-emerald-400/10 border-emerald-400/25',
    'text-amber-300 bg-amber-400/10 border-amber-400/25',
    'text-rose-300 bg-rose-400/10 border-rose-400/25',
    'text-cyan-300 bg-cyan-400/10 border-cyan-400/25',
  ];
  let h = 0;
  for (let i = 0; i < label.length; i++) h = (h * 31 + label.charCodeAt(i)) >>> 0;
  return colors[h % colors.length];
}

export default function DocIndexPage() {
  const docIndex = useDocIndex();
  const server = useServer();
  const [showBuildModal, setShowBuildModal] = createSignal(false);
  const [isRebuild, setIsRebuild] = createSignal(false);
  const [query, setQuery] = createSignal('');
  const [searchResults, setSearchResults] = createSignal<DocSearchResult[]>([]);
  const [searchLoading, setSearchLoading] = createSignal(false);
  const [searched, setSearched] = createSignal(false);
  let searchTimer: ReturnType<typeof setTimeout> | null = null;

  onCleanup(() => { if (searchTimer) clearTimeout(searchTimer); });

  const openBuildModal = (rebuild: boolean) => {
    setIsRebuild(rebuild);
    setShowBuildModal(true);
  };

  const handleConfirmBuild = () => {
    setShowBuildModal(false);
    docIndex.build(isRebuild());
  };

  // Debounced search
  const doSearch = (q: string) => {
    setQuery(q);
    if (searchTimer) clearTimeout(searchTimer);
    if (!q.trim()) {
      setSearchResults([]);
      setSearched(false);
      return;
    }
    searchTimer = setTimeout(async () => {
      setSearchLoading(true);
      try {
        const hits = await searchDocIndex(q, server.directory() || undefined);
        setSearchResults(hits || []);
        setSearched(true);
      } catch (e) {
        console.error('docindex search failed:', e);
        setSearchResults([]);
        setSearched(true);
      } finally {
        setSearchLoading(false);
      }
    }, 300);
  };

  const totalPages = () => docIndex.docs().reduce((s, d) => s + d.pageCount, 0);
  const lastIndexed = () => {
    const dates = docIndex.docs().map(d => d.indexedAt).filter(Boolean);
    if (!dates.length) return null;
    return Math.max(...dates);
  };

  return (
    <div class="app-page">
      <SessionSidebar />

      <div class="app-main overflow-hidden bg-[color:var(--bg-base)] flex flex-col min-h-0 min-w-0">
        <MobileHeader title="文档知识库" />
        {/* Header */}
        <div class="hidden md:flex app-header border-b border-[color:var(--border-subtle)] bg-[color:var(--bg-surface)] px-4 py-2.5 items-center gap-3">
          <div class="flex items-center gap-2 shrink-0">
            <svg class="w-4 h-4 text-[color:var(--accent)]" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="1.8">
              <path stroke-linecap="round" stroke-linejoin="round" d="M21 21l-5.197-5.197m0 0A7.5 7.5 0 105.196 5.196a7.5 7.5 0 0010.607 10.607z" />
            </svg>
            <h1 class="text-[14px] font-semibold text-zinc-100">文档知识库</h1>
          </div>

          <Show when={docIndex.building()}>
            <div class="flex items-center gap-1.5 text-[11px] text-zinc-400">
              <div class="w-2 h-2 rounded-full bg-[color:var(--accent)] animate-pulse" />
              <Show when={docIndex.progress() && docIndex.progress()!.total > 0} fallback={'索引中…'}>
                {(() => {
                  const p = docIndex.progress()!;
                  return <>{p.completed + p.failed} / {p.total} 个文件</>;
                })()}
              </Show>
            </div>
          </Show>

          <div class="flex-1" />

          <div class="text-[11px] text-zinc-500 hidden lg:flex items-center gap-2">
            <span class="text-zinc-300 font-medium">{docIndex.docs().length}</span> 个文件
            <span class="text-zinc-700">·</span>
            <span class="text-zinc-300 font-medium">{totalPages()}</span> 个章节
          </div>

          <Show when={docIndex.docs().length > 0}>
            <button
              onClick={() => openBuildModal(true)}
              disabled={docIndex.building() || docIndex.loading()}
              class="h-7 px-2.5 rounded-md text-[12px] bg-[color:var(--bg-elevated)] border border-[color:var(--border-subtle)] text-zinc-400 hover:text-zinc-200 hover:border-[color:var(--border-default)] disabled:opacity-50 transition flex items-center gap-1.5"
            >
              <svg class="w-3 h-3" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2">
                <path stroke-linecap="round" stroke-linejoin="round" d="M4 4v5h.582m15.356 2A8.001 8.001 0 004.582 9m0 0H9m11 11v-5h-.581m0 0a8.003 8.003 0 01-15.357-2m15.357 2H15" />
              </svg>
              重建
            </button>
          </Show>

          <button
            onClick={() => openBuildModal(false)}
            disabled={docIndex.building() || docIndex.loading()}
            class="h-7 px-3 rounded-md text-[12px] font-medium bg-[color:var(--accent)] text-[color:var(--on-primary)] hover:bg-[color:var(--accent-hover)] disabled:opacity-50 disabled:cursor-not-allowed transition flex items-center gap-1.5"
          >
            <Show when={docIndex.building()} fallback={
              <svg class="w-3 h-3" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2.5">
                <path stroke-linecap="round" stroke-linejoin="round" d="M12 6.042A8.967 8.967 0 006 3.75c-1.052 0-2.062.18-3 .512v14.25A8.987 8.987 0 016 18c2.305 0 4.408.867 6 2.292m0-14.25a8.966 8.966 0 016-2.292c1.052 0 2.062.18 3 .512v14.25A8.987 8.987 0 0018 18a8.967 8.967 0 00-6 2.292m0-14.25v14.25" />
              </svg>
            }>
              <div class="w-3 h-3 border-2 border-white border-t-transparent rounded-full animate-spin" />
            </Show>
            {docIndex.building() ? '索引中…' : '索引文档'}
          </button>
        </div>

        {/* Progress bar during indexing */}
        <Show when={docIndex.building() && docIndex.progress() && docIndex.progress()!.total > 0}>
          <IndexProgressBar progress={docIndex.progress()!} />
        </Show>

        {/* Content */}
        <div class="flex-1 min-h-0 overflow-hidden flex flex-col">

          {/* Loading */}
          <Show when={docIndex.loading() && docIndex.docs().length === 0}>
            <div class="flex items-center justify-center flex-1">
              <div class="flex flex-col items-center gap-3">
                <div class="w-5 h-5 border-2 border-[color:var(--accent)] border-t-transparent rounded-full animate-spin" />
                <p class="text-[12px] text-zinc-500">加载中…</p>
              </div>
            </div>
          </Show>

          {/* Empty state */}
          <Show when={docIndex.docs().length === 0 && !docIndex.loading()}>
            <div class="flex flex-col items-center justify-center flex-1 text-center px-8">
              <svg class="w-10 h-10 text-zinc-700 mb-3" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="1.2">
                <path stroke-linecap="round" stroke-linejoin="round" d="M12 6.042A8.967 8.967 0 006 3.75c-1.052 0-2.062.18-3 .512v14.25A8.987 8.987 0 016 18c2.305 0 4.408.867 6 2.292m0-14.25a8.966 8.966 0 016-2.292c1.052 0 2.062.18 3 .512v14.25A8.987 8.987 0 0018 18a8.967 8.967 0 00-6 2.292m0-14.25v14.25" />
              </svg>
              <p class="text-[14px] font-semibold text-zinc-300">暂无已索引文档</p>
              <p class="text-[12px] text-zinc-500 mt-1.5 max-w-[320px] leading-relaxed">
                索引工作区中的 Markdown / TXT 文档，构建向量+关键词知识库，支持语义检索。
              </p>
              <Show when={!docIndex.building()}>
                <button
                  onClick={() => openBuildModal(false)}
                  class="mt-4 h-8 px-4 rounded-lg text-[12px] font-medium bg-[color:var(--accent)] text-[color:var(--on-primary)] hover:bg-[color:var(--accent-hover)] transition"
                >
                  索引文档
                </button>
              </Show>
              <Show when={docIndex.building()}>
                <div class="mt-4 flex flex-col items-center gap-3">
                  <div class="w-5 h-5 border-2 border-[color:var(--accent)] border-t-transparent rounded-full animate-spin" />
                  <Show when={docIndex.progress() && docIndex.progress()!.total > 0} fallback={
                    <p class="text-[12px] text-zinc-400">索引进行中…</p>
                  }>
                    <IndexProgressBar progress={docIndex.progress()!} variant="stacked" />
                  </Show>
                </div>
              </Show>
            </div>
          </Show>

          {/* RAG search interface */}
          <Show when={docIndex.docs().length > 0}>
            <div class="flex-1 min-h-0 overflow-y-auto">
              <div class="w-full max-w-4xl mx-auto px-4 sm:px-6 py-5 min-w-0">

                {/* Search bar */}
                <div class="mb-6">
                  <div class="relative">
                    <svg class="absolute left-3.5 top-1/2 -translate-y-1/2 w-4 h-4 text-zinc-500" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2">
                      <path stroke-linecap="round" stroke-linejoin="round" d="M21 21l-5.197-5.197m0 0A7.5 7.5 0 105.196 5.196a7.5 7.5 0 0010.607 10.607z" />
                    </svg>
                    <input
                      type="text"
                      placeholder="搜索文档内容…（支持关键词和语义检索）"
                      value={query()}
                      onInput={e => doSearch(e.currentTarget.value)}
                      class="h-11 pl-11 pr-4 w-full rounded-xl text-[13px] bg-[color:var(--bg-surface)] border border-[color:var(--border-subtle)] text-zinc-200 placeholder-zinc-600 focus:outline-none focus:border-[color:var(--accent)] focus:ring-1 focus:ring-[color:var(--accent)]/20 transition"
                    />
                    <Show when={query()}>
                      <button
                        onClick={() => { setQuery(''); setSearchResults([]); setSearched(false); }}
                        class="absolute right-3 top-1/2 -translate-y-1/2 w-5 h-5 rounded-full flex items-center justify-center text-zinc-500 hover:text-zinc-300 hover:bg-[color:var(--bg-elevated)] transition"
                      >
                        <svg class="w-3 h-3" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2.5">
                          <path stroke-linecap="round" stroke-linejoin="round" d="M6 18L18 6M6 6l12 12" />
                        </svg>
                      </button>
                    </Show>
                  </div>
                  <div class="flex items-center gap-3 mt-2 text-[11px] text-zinc-600">
                    <span>
                      <span class="text-zinc-400 font-medium">{docIndex.docs().length}</span> 个文件已索引
                    </span>
                    <span>·</span>
                    <span>
                      <span class="text-zinc-400 font-medium">{totalPages()}</span> 个章节
                    </span>
                    <Show when={lastIndexed()}>
                      <span>·</span>
                      <span>上次索引 {formatDate(lastIndexed()!)}</span>
                    </Show>
                  </div>
                </div>

                {/* Search loading */}
                <Show when={searchLoading()}>
                  <div class="flex items-center justify-center py-12">
                    <div class="flex items-center gap-2 text-[12px] text-zinc-500">
                      <div class="w-4 h-4 border-2 border-[color:var(--accent)] border-t-transparent rounded-full animate-spin" />
                      检索中…
                    </div>
                  </div>
                </Show>

                {/* Search results */}
                <Show when={!searchLoading() && searched()}>
                  <Show
                    when={searchResults().length > 0}
                    fallback={
                      <div class="text-center py-12">
                        <p class="text-[13px] text-zinc-500">没有找到匹配 "{query()}" 的内容</p>
                      </div>
                    }
                  >
                    <div class="space-y-2">
                      <For each={searchResults()}>
                        {(hit) => (
                          <div class="rounded-xl border border-[color:var(--border-subtle)] bg-[color:var(--bg-surface)] p-4 hover:border-[color:var(--border-default)] transition group">
                            {/* Header: filename + score */}
                            <div class="flex items-center gap-2 mb-2">
                              <svg class="w-3.5 h-3.5 text-zinc-500 shrink-0" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="1.8">
                                <path stroke-linecap="round" stroke-linejoin="round" d="M19.5 14.25v-2.625a3.375 3.375 0 00-3.375-3.375h-1.5A1.125 1.125 0 0113.5 7.125v-1.5a3.375 3.375 0 00-3.375-3.375H8.25m2.25 0H5.625c-.621 0-1.125.504-1.125 1.125v17.25c0 .621.504 1.125 1.125 1.125h12.75c.621 0 1.125-.504 1.125-1.125V11.25a9 9 0 00-9-9z" />
                              </svg>
                              <span class="text-[12px] text-zinc-300 font-mono truncate">{docBasename(hit.docPath)}</span>
                              <Show when={hit.sectionTitle}>
                                <span class="text-[11px] text-zinc-600">·</span>
                                <span class="text-[11px] text-zinc-500 truncate">{hit.sectionTitle}</span>
                              </Show>
                              <div class="flex-1" />
                              <div class="flex items-center gap-1.5">
                                <div class="h-1 w-10 rounded-full bg-zinc-800 overflow-hidden">
                                  <div
                                    class="h-full rounded-full bg-[color:var(--accent)]/60"
                                    style={{ width: scorePercent(hit.score) }}
                                  />
                                </div>
                                <span class="text-[10px] text-zinc-600 tabular-nums font-mono">{scorePercent(hit.score)}</span>
                              </div>
                            </div>

                            {/* Labels */}
                            <Show when={hit.labels && hit.labels.length > 0}>
                              <div class="flex flex-wrap gap-1 mb-2">
                                <For each={hit.labels}>
                                  {(label) => (
                                    <span class={`text-[10px] px-1.5 py-0.5 rounded border font-medium ${labelColor(label)}`}>
                                      {label}
                                    </span>
                                  )}
                                </For>
                              </div>
                            </Show>

                            {/* Summary */}
                            <Show when={hit.summary}>
                              <p class="text-[12px] text-zinc-400 leading-relaxed line-clamp-3">
                                {hit.summary}
                              </p>
                            </Show>

                            {/* Footer: path + date */}
                            <div class="flex items-center gap-2 mt-2 pt-2 border-t border-[color:var(--border-subtle)]/40 text-[10px] text-zinc-600">
                              <span class="truncate font-mono" title={hit.docPath}>{hit.docPath}</span>
                              <div class="flex-1" />
                              <Show when={hit.indexedAt}>
                                <span>{formatDate(hit.indexedAt)}</span>
                              </Show>
                            </div>
                          </div>
                        )}
                      </For>
                    </div>
                  </Show>
                </Show>

                {/* Initial state: show docs overview when no search */}
                <Show when={!searched()}>
                  <div class="space-y-1.5">
                    <For each={docIndex.docs()}>
                      {(doc) => {
                        const ext = docBasename(doc.docPath).split('.').pop()?.toLowerCase() || '';
                        return (
                          <div class="rounded-lg border border-[color:var(--border-subtle)]/60 bg-[color:var(--bg-surface)]/50 px-4 py-2.5 flex items-center gap-3 group hover:bg-[color:var(--bg-surface)] transition">
                            <svg class="w-3.5 h-3.5 text-zinc-600 shrink-0" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="1.8">
                              <path stroke-linecap="round" stroke-linejoin="round" d="M19.5 14.25v-2.625a3.375 3.375 0 00-3.375-3.375h-1.5A1.125 1.125 0 0113.5 7.125v-1.5a3.375 3.375 0 00-3.375-3.375H8.25m2.25 0H5.625c-.621 0-1.125.504-1.125 1.125v17.25c0 .621.504 1.125 1.125 1.125h12.75c.621 0 1.125-.504 1.125-1.125V11.25a9 9 0 00-9-9z" />
                            </svg>
                            <span class="text-[12px] text-zinc-400 font-mono truncate flex-1">{docBasename(doc.docPath)}</span>
                            <span class={`text-[9px] font-bold uppercase tracking-wider px-1.5 py-0.5 rounded border font-mono
                              ${ext === 'md' || ext === 'mdc' ? 'text-zinc-300 bg-zinc-300/10 border-zinc-300/20' :
                                ext === 'rst' ? 'text-sky-300 bg-sky-400/10 border-sky-400/20' :
                                'text-zinc-400 bg-zinc-400/10 border-zinc-400/20'}`}>
                              {ext || 'txt'}
                            </span>
                            <Show when={(doc.labelCount || 0) > 0}>
                              <span class="text-[10px] text-zinc-600 tabular-nums">{doc.labelCount} 标签</span>
                            </Show>
                            <span class="text-[10px] text-zinc-700 tabular-nums">{doc.pageCount} 页</span>
                          </div>
                        );
                      }}
                    </For>
                  </div>
                </Show>

              </div>
            </div>
          </Show>
        </div>
      </div>

      {/* Build modal */}
      <Show when={showBuildModal()}>
        <div
          class="fixed inset-0 z-50 bg-black/60 backdrop-blur-[2px] flex items-center justify-center p-4"
          onClick={(e) => { if (e.target === e.currentTarget) setShowBuildModal(false); }}
        >
          <div class="w-full max-w-[400px] bg-[color:var(--bg-surface)] border border-[color:var(--border-default)] rounded-2xl shadow-[0_24px_64px_rgba(0,0,0,0.6)] flex flex-col overflow-hidden">
            <div class="px-6 pt-6 pb-4">
              <div class="flex items-start justify-between gap-3">
                <div>
                  <h2 class="text-[15px] font-semibold text-zinc-100">
                    {isRebuild() ? '重建索引' : '索引文档'}
                  </h2>
                  <p class="text-[12px] text-zinc-500 mt-1 leading-relaxed">
                    {isRebuild()
                      ? '从头重新扫描并索引所有文档。'
                      : '扫描工作区中的 Markdown / TXT 文档，自动提取关键词、生成摘要并建立向量索引。无需 LLM。'}
                  </p>
                </div>
                <button
                  onClick={() => setShowBuildModal(false)}
                  class="w-7 h-7 rounded-lg flex items-center justify-center text-zinc-500 hover:text-zinc-200 hover:bg-[color:var(--bg-elevated)] transition shrink-0"
                >
                  <svg class="w-4 h-4" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2.5">
                    <path stroke-linecap="round" stroke-linejoin="round" d="M6 18L18 6M6 6l12 12" />
                  </svg>
                </button>
              </div>
            </div>

            <div class="px-6 py-4 border-t border-[color:var(--border-subtle)] flex items-center justify-end gap-3">
              <button
                onClick={() => setShowBuildModal(false)}
                class="h-8 px-4 rounded-lg text-[12px] text-zinc-400 hover:text-zinc-200 hover:bg-[color:var(--bg-elevated)] transition"
              >
                取消
              </button>
              <button
                onClick={handleConfirmBuild}
                class="h-8 px-4 rounded-lg text-[12px] font-medium bg-[color:var(--accent)] text-[color:var(--on-primary)] hover:bg-[color:var(--accent-hover)] transition flex items-center gap-1.5"
              >
                <svg class="w-3 h-3" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2.5">
                  <path stroke-linecap="round" stroke-linejoin="round" d="M5 3l14 9-14 9V3z" />
                </svg>
                {isRebuild() ? '重建' : '开始索引'}
              </button>
            </div>
          </div>
        </div>
      </Show>
    </div>
  );
}
