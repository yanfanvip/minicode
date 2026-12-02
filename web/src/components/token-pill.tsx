import { createEffect, createMemo, createSignal, For, on, onCleanup, onMount, Show } from 'solid-js';
import { useSession } from '../context/session';
import { getContextComposition, getSessionCacheSummary, type ContextComposition, type SessionCacheSummary, type MessageWithParts } from '../api/client';

interface Totals {
  input: number;
  output: number;
  reasoning: number;
  cacheRead: number;
  cacheWrite: number;
  total: number;
}

function formatTokens(n: number): string {
  if (n < 1000) return n.toString();
  if (n < 10_000) return (n / 1000).toFixed(2).replace(/\.?0+$/, '') + 'K';
  if (n < 1_000_000) return (n / 1000).toFixed(1).replace(/\.0$/, '') + 'K';
  return (n / 1_000_000).toFixed(2).replace(/\.?0+$/, '') + 'M';
}

function summaryToTotals(s: SessionCacheSummary): Totals {
  return {
    input: s.totalInputTokens,
    output: s.totalOutputTokens,
    reasoning: s.totalReasoningTokens,
    cacheRead: s.totalCacheRead,
    cacheWrite: s.totalCacheWrite,
    total: s.totalInputTokens + s.totalOutputTokens,
  };
}

const SUMMARY_REFRESH_MS = 5000;
const summaryCache = new Map<string, { summary: SessionCacheSummary; fetchedAt: number }>();
const summaryInflight = new Map<string, Promise<SessionCacheSummary | null>>();

async function fetchCachedSummary(sessionId: string, force = false): Promise<SessionCacheSummary | null> {
  const cached = summaryCache.get(sessionId);
  if (!force && cached && Date.now() - cached.fetchedAt < SUMMARY_REFRESH_MS) {
    return cached.summary;
  }

  const inflight = summaryInflight.get(sessionId);
  if (inflight) return inflight;

  const next = getSessionCacheSummary(sessionId)
    .then((summary) => {
      summaryCache.set(sessionId, { summary, fetchedAt: Date.now() });
      return summary;
    })
    .catch(() => {
      return null;
    })
    .finally(() => {
      summaryInflight.delete(sessionId);
    });
  summaryInflight.set(sessionId, next);
  return next;
}

export default function TokenPill(props: { messages?: () => MessageWithParts[]; compact?: boolean } = {}) {
  const session = useSession();
  const [summary, setSummary] = createSignal<SessionCacheSummary | null>(null);
  const [composition, setComposition] = createSignal<ContextComposition | null>(null);

  const refreshComposition = async (sessionId: string) => {
    try {
      const comp = await getContextComposition(sessionId);
      if (session.activeSession()?.id !== sessionId) return;
      setComposition(comp?.blocks?.length ? comp : null);
    } catch {
      // Disclosure data is optional; keep whatever we had.
    }
  };

  const refreshSummary = async (sessionId: string, force = false) => {
    const next = await fetchCachedSummary(sessionId, force);
    if (!next || session.activeSession()?.id !== sessionId) return;
    setSummary(next);
    void refreshComposition(sessionId);
  };

  createEffect(on(
    () => props.messages ? '' : (session.activeSession()?.id ?? ''),
    (id) => {
      if (!id) {
        setSummary(null);
        setComposition(null);
        return;
      }
      const cached = summaryCache.get(id);
      setSummary(cached?.summary ?? null);
      void refreshSummary(id);
    },
  ));

  onMount(() => {
    if (props.messages) return;
    const timer = setInterval(() => {
      const id = session.activeSession()?.id;
      if (id) void refreshSummary(id, true);
    }, SUMMARY_REFRESH_MS);
    onCleanup(() => clearInterval(timer));
  });

  const totals = createMemo<Totals>(() => {
    // When messages prop is provided (e.g. plan-detail), compute from frontend messages.
    if (props.messages) {
      const out: Totals = {
        input: 0, output: 0, reasoning: 0, cacheRead: 0, cacheWrite: 0, total: 0,
      };
      for (const m of props.messages()) {
        const t = m.info.tokens;
        if (!t) continue;
        out.input      += t.input ?? 0;
        out.output     += t.output ?? 0;
        out.reasoning  += t.reasoning ?? 0;
        out.cacheRead  += t.cacheRead ?? 0;
        out.cacheWrite += t.cacheWrite ?? 0;
      }
      out.total = out.input + out.output;
      return out;
    }
    // Otherwise use DB statistics from API.
    const s = summary();
    if (s) return summaryToTotals(s);
    return { input: 0, output: 0, reasoning: 0, cacheRead: 0, cacheWrite: 0, total: 0 };
  });

  const hasData = () => totals().total > 0;

  return (
    <Show when={hasData()}>
      <div class={`group relative z-[110] flex items-center gap-1 shrink-0 h-7 px-2 rounded-md border border-[color:var(--border-subtle)] bg-[color:var(--bg-elevated)] cursor-default select-none ${props.compact ? 'text-[10px]' : ''}`}>
        <svg class="w-3 h-3 text-zinc-500 shrink-0" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="1.8">
          <path stroke-linecap="round" stroke-linejoin="round" d="M9 17v-6a2 2 0 012-2h2a2 2 0 012 2v6m-6 0h6m-9 0h12M5 21h14a2 2 0 002-2V5a2 2 0 00-2-2H5a2 2 0 00-2 2v14a2 2 0 002 2z" />
        </svg>
        <span class={`font-medium text-zinc-300 tabular-nums ${props.compact ? 'text-[10px]' : 'text-[11px]'}`}>
          {formatTokens(totals().total)}
        </span>
        <Show when={!props.compact}>
          <span class="text-[10px] text-zinc-500">Token</span>
        </Show>

        {/* Hover breakdown — pt bridge keeps hover alive while moving into the panel */}
        <div
          class="absolute top-full right-0 pt-1.5 w-64 opacity-0 pointer-events-none group-hover:opacity-100 group-hover:pointer-events-auto transition-opacity"
          style={{ 'z-index': 9999 }}
        >
          <div class="p-3 rounded-lg border border-[color:var(--border-default)] bg-[color:var(--bg-overlay)] shadow-xl">
            <div class="text-[10px] uppercase tracking-wider text-zinc-500 font-semibold mb-2">会话用量</div>
            <Row label="总输入" value={totals().input} dot="bg-[color:var(--accent)]" />
            <Row label="总输出" value={totals().output} dot="bg-emerald-400" />
            <Row label="缓存输入" value={totals().cacheRead} dot="bg-amber-400" dim={totals().cacheRead === 0} />
            <Row label="未缓存输入" value={Math.max(0, totals().input - totals().cacheRead)} dot="bg-sky-400" />
            <Row label="推理" value={totals().reasoning} dot="bg-violet-400" dim={totals().reasoning === 0} />
            <div class="mt-2 pt-2 border-t border-[color:var(--border-subtle)] flex items-center justify-between">
              <span class="text-[11px] font-semibold text-zinc-200">合计</span>
              <span class="text-[12px] font-mono tabular-nums text-zinc-100">
                {totals().total.toLocaleString()}
              </span>
            </div>

            {/* Context disclosure — per-block composition of the latest request */}
            <Show when={composition()}>
              <div class="mt-2 pt-2 border-t border-[color:var(--border-subtle)]">
                <div class="text-[10px] uppercase tracking-wider text-zinc-500 font-semibold mb-1.5">上次请求构成</div>
                <For each={composition()!.blocks}>
                  {(b) => {
                    const pct = () => {
                      const w = composition()!.windowTokens;
                      return w > 0 ? Math.min(100, (b.tokens / w) * 100) : 0;
                    };
                    return (
                      <div class="py-0.5">
                        <div class="flex items-center justify-between gap-2">
                          <span class="text-[11px] text-zinc-400 truncate">{b.name}</span>
                          <span class="text-[11px] font-mono tabular-nums text-zinc-200 shrink-0">{b.tokens.toLocaleString()}</span>
                        </div>
                        <div class="mt-0.5 h-1 rounded-full bg-[color:var(--border-subtle)] overflow-hidden">
                          <div class="h-full rounded-full bg-[color:var(--accent)] opacity-80" style={{ width: `${pct()}%` }} />
                        </div>
                      </div>
                    );
                  }}
                </For>
                <div class="mt-1.5 flex items-center justify-between text-[10px] text-zinc-500">
                  <span>合计 {composition()!.totalTokens.toLocaleString()}</span>
                  <span>窗口 {formatTokens(composition()!.windowTokens)}</span>
                </div>
              </div>
            </Show>
          </div>
        </div>
      </div>
    </Show>
  );
}

function Row(props: { label: string; value: number; dot: string; dim?: boolean }) {
  return (
    <div class="flex items-center justify-between py-0.5" classList={{ 'opacity-30': props.dim }}>
      <div class="flex items-center gap-1.5">
        <span class={`w-1.5 h-1.5 rounded-full ${props.dot}`} />
        <span class="text-[11.5px] text-zinc-400">{props.label}</span>
      </div>
      <span class="text-[11.5px] font-mono tabular-nums text-zinc-200">{props.value.toLocaleString()}</span>
    </div>
  );
}
