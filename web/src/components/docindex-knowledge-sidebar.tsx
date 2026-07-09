import { Show, For, createMemo } from 'solid-js';
import type { DocSummary, DocPageEntry } from '../api/client';
import MarkdownContent from './markdown-content';

export interface KnowledgePointSource {
  page: DocPageEntry;
  sectionTitle: string;
}

export interface KnowledgePointHit {
  label: string;
  sources: KnowledgePointSource[];
}

export function buildKnowledgePoints(doc: DocSummary | null | undefined): KnowledgePointHit[] {
  if (!doc?.pages?.length) return [];
  const map = new Map<string, DocPageEntry[]>();
  for (const page of doc.pages) {
    for (const label of page.labels || []) {
      if (!label.trim()) continue;
      const list = map.get(label) || [];
      list.push(page);
      map.set(label, list);
    }
  }
  return [...map.entries()]
    .sort(([a], [b]) => a.localeCompare(b, undefined, { sensitivity: 'base' }))
    .map(([label, pages]) => ({
      label,
      sources: pages.map((page) => ({
        page,
        sectionTitle: page.sectionTitle || (page.pageNum > 1 ? `第 ${page.pageNum} 页` : '全文'),
      })),
    }));
}

function labelColor(label: string): string {
  const labelColors = [
    'text-violet-300 bg-violet-400/10 border-violet-400/25',
    'text-sky-300 bg-sky-400/10 border-sky-400/25',
    'text-emerald-300 bg-emerald-400/10 border-emerald-400/25',
    'text-amber-300 bg-amber-400/10 border-amber-400/25',
    'text-rose-300 bg-rose-400/10 border-rose-400/25',
    'text-cyan-300 bg-cyan-400/10 border-cyan-400/25',
  ];
  let h = 0;
  for (let i = 0; i < label.length; i++) h = (h * 31 + label.charCodeAt(i)) >>> 0;
  return labelColors[h % labelColors.length];
}

function docBasename(docPath: string): string {
  return docPath.split('/').pop() || docPath;
}

interface DocKnowledgeSidebarProps {
  doc: DocSummary;
  loading: boolean;
  selectedLabel: string | null;
  onSelectLabel: (label: string | null) => void;
  onClose: () => void;
}

export default function DocKnowledgeSidebar(props: DocKnowledgeSidebarProps) {
  const knowledgePoints = createMemo(() => buildKnowledgePoints(props.doc));
  const selectedHit = createMemo(() =>
    knowledgePoints().find((kp) => kp.label === props.selectedLabel) ?? null,
  );

  return (
    <div class="flex flex-col h-full min-h-0 min-w-0 overflow-x-hidden">
      <div class="shrink-0 px-4 py-3 border-b border-[color:var(--border-subtle)] flex items-start gap-2 safe-top">
        <div class="flex-1 min-w-0">
          <h2 class="text-[14px] font-semibold text-zinc-100 truncate" title={props.doc.docPath}>
            {docBasename(props.doc.docPath)}
          </h2>
          <p class="text-[10px] text-zinc-500 font-mono truncate mt-0.5" title={props.doc.docPath}>
            {props.doc.docPath}
          </p>
        </div>
        <button
          type="button"
          onClick={props.onClose}
          class="w-8 h-8 rounded-lg flex items-center justify-center text-zinc-500 hover:text-zinc-200 hover:bg-[color:var(--bg-elevated)] transition shrink-0"
          aria-label="关闭"
        >
          <svg class="w-4 h-4" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2.5">
            <path stroke-linecap="round" stroke-linejoin="round" d="M6 18L18 6M6 6l12 12" />
          </svg>
        </button>
      </div>

      <div class="shrink-0 px-4 py-3 border-b border-[color:var(--border-subtle)] grid grid-cols-3 gap-2">
        <div class="rounded-lg border border-[color:var(--border-subtle)] bg-[color:var(--bg-base)] px-2 py-2 text-center">
          <div class="text-[15px] font-semibold text-zinc-100 tabular-nums">
            {props.doc.sectionCount || props.doc.pageCount}
          </div>
          <div class="text-[10px] text-zinc-500">章节</div>
        </div>
        <div class="rounded-lg border border-[color:var(--border-subtle)] bg-[color:var(--bg-base)] px-2 py-2 text-center">
          <div class="text-[15px] font-semibold text-violet-300 tabular-nums">
            {props.doc.labelCount || props.doc.labels?.length || 0}
          </div>
          <div class="text-[10px] text-zinc-500">知识点</div>
        </div>
        <div class="rounded-lg border border-[color:var(--border-subtle)] bg-[color:var(--bg-base)] px-2 py-2 text-center">
          <div
            class={`text-[15px] font-semibold tabular-nums ${props.doc.hasEmbedding ? 'text-emerald-400' : 'text-zinc-500'}`}
          >
            {props.doc.hasEmbedding ? '✓' : '—'}
          </div>
          <div class="text-[10px] text-zinc-500">向量化</div>
        </div>
      </div>

      <div class="shrink-0 px-4 pt-3 pb-2">
        <h3 class="text-[11px] font-semibold uppercase tracking-wider text-zinc-500">知识点</h3>
      </div>

      <div class="flex-1 min-h-0 overflow-y-auto px-4 pb-3">
        <Show
          when={props.loading}
          fallback={
            <Show
              when={knowledgePoints().length > 0}
              fallback={
                <p class="text-[12px] text-zinc-600 py-6 text-center">暂无知识点标签——请重建索引。</p>
              }
            >
              <div class="flex flex-col gap-2">
                <For each={knowledgePoints()}>
                  {(kp) => {
                    const active = () => props.selectedLabel === kp.label;
                    return (
                      <button
                        type="button"
                        onClick={() => props.onSelectLabel(active() ? null : kp.label)}
                        class={`w-full text-left rounded-xl border px-3 py-2.5 transition-all ${
                          active()
                            ? 'border-[color:var(--accent)]/40 bg-[color:var(--accent)]/5 ring-1 ring-inset ring-[color:var(--accent)]/20'
                            : 'border-[color:var(--border-subtle)] bg-[color:var(--bg-base)] hover:border-[color:var(--border-default)] hover:bg-[color:var(--bg-elevated)]'
                        }`}
                      >
                        <div class="flex items-start gap-2">
                          <span
                            class={`inline-flex items-center text-[11px] font-medium px-2.5 py-1 rounded-full border ${labelColor(kp.label)}`}
                          >
                            {kp.label}
                          </span>
                          <Show when={kp.sources.length > 1}>
                            <span class="text-[10px] text-zinc-500 shrink-0 pt-1">
                              {kp.sources.length} 处来源
                            </span>
                          </Show>
                        </div>
                        <p class="mt-1.5 text-[11px] text-zinc-500 line-clamp-1">
                          {kp.sources[0].sectionTitle}
                          <Show when={kp.sources.length > 1}> 等 {kp.sources.length} 处</Show>
                        </p>
                      </button>
                    );
                  }}
                </For>
              </div>
            </Show>
          }
        >
          <div class="flex justify-center py-10">
            <div class="w-5 h-5 border-2 border-[color:var(--accent)] border-t-transparent rounded-full animate-spin" />
          </div>
        </Show>
      </div>

      <Show when={selectedHit()}>
        {(hit) => (
          <div class="shrink-0 border-t border-[color:var(--border-subtle)] bg-[color:var(--bg-base)] flex flex-col max-h-[min(42vh,320px)] min-h-0">
            <div class="shrink-0 px-4 py-2.5 border-b border-[color:var(--border-subtle)]/60">
              <h3 class="text-[11px] font-semibold uppercase tracking-wider text-zinc-500">来源与摘要</h3>
              <p class="text-[12px] font-medium text-zinc-200 mt-1">{hit().label}</p>
            </div>
            <div class="flex-1 min-h-0 overflow-y-auto px-4 py-3 space-y-3">
              <For each={hit().sources}>
                {(source) => (
                  <div class="rounded-lg border border-[color:var(--border-subtle)] bg-[color:var(--bg-surface)] px-3 py-2.5">
                    <div class="flex items-center gap-2 flex-wrap mb-2">
                      <span class="text-[10px] font-mono text-zinc-500 truncate max-w-full" title={props.doc.docPath}>
                        {props.doc.docPath}
                      </span>
                    </div>
                    <div class="flex items-center gap-2 flex-wrap mb-2">
                      <span class="text-[11px] text-violet-300/90">{source.sectionTitle}</span>
                      <Show when={source.page.headingLevel}>
                        <span class="text-[9px] text-zinc-600">H{source.page.headingLevel}</span>
                      </Show>
                      <Show when={source.page.hasEmbedding}>
                        <span class="text-[9px] text-emerald-400/90">已向量化</span>
                      </Show>
                    </div>
                    <Show
                      when={source.page.summary?.trim()}
                      fallback={<p class="text-[11px] text-zinc-600 italic">暂无内容摘要</p>}
                    >
                      <div class="text-[12px] text-zinc-400 leading-relaxed prose-chat prose-chat-preview line-clamp-6 min-w-0 overflow-x-auto max-w-full break-words">
                        <MarkdownContent text={source.page.summary || ''} />
                      </div>
                    </Show>
                  </div>
                )}
              </For>
            </div>
          </div>
        )}
      </Show>
    </div>
  );
}
