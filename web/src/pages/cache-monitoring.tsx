import { createSignal, createEffect, Show } from 'solid-js';
import { useServer } from '../context/server';
import { getOverallCacheStats, OverallCacheStats } from '../api/client';
import SessionSidebar from '../components/session-sidebar';
import MobileHeader from '../components/mobile-header';

function formatTokens(n: number): string {
  if (n >= 1_000_000) return `${(n / 1_000_000).toFixed(2)}M`;
  if (n >= 1_000) return `${(n / 1_000).toFixed(2)}K`;
  return String(n);
}

function formatContextWindow(tokens?: number): string {
  if (!tokens || tokens <= 0) return '-';
  if (tokens >= 1_000_000) {
    const m = tokens / 1_000_000;
    return Number.isInteger(m) ? `${m}M` : `${m.toFixed(1)}M`;
  }
  if (tokens >= 1_000) {
    const k = tokens / 1_000;
    return Number.isInteger(k) ? `${k}K` : `${k.toFixed(0)}K`;
  }
  return String(tokens);
}

function formatPercent(rate: number): string {
  return `${(rate * 100).toFixed(1)}%`;
}

function formatTimeRange(range: string): string {
  const map: Record<string, string> = {
    today: '今天',
    week: '最近7天',
    month: '最近30天',
    all: '全部时间'
  };
  return map[range] || range;
}

function formatTimestamp(ts: number): string {
  if (!ts) return '-';
  const d = new Date(ts);
  const mm = String(d.getMonth() + 1).padStart(2, '0');
  const dd = String(d.getDate()).padStart(2, '0');
  const hh = String(d.getHours()).padStart(2, '0');
  const mi = String(d.getMinutes()).padStart(2, '0');
  return `${mm}-${dd} ${hh}:${mi}`;
}

function sessionTypeLabel(t: string): string {
  if (t === 'plan') return '计划看板';
  return '编码';
}

function compactionReasonLabel(reason: string): string {
  if (!reason) return '-';
  if (reason.startsWith('context-length-')) {
    const sub = reason.slice('context-length-'.length);
    if (sub === 'soft-limit-llm') return '上下文超限 · LLM 摘要';
    if (sub === 'hard-limit-truncate') return '上下文超限 · 截断';
    if (sub === 'tool-compression') return '上下文超限 · 工具输出压缩';
    if (sub === 'tool-pruning') return '上下文超限 · 工具链裁剪';
    if (sub === 'hard-limit-target-unreachable') return '上下文超限 · 目标不可达';
    return `上下文超限 · ${sub}`;
  }
  if (reason === 'soft-limit-llm') return '软限制 · LLM 摘要';
  if (reason === 'soft-limit-truncate') return '软限制 · 截断保留';
  if (reason === 'hard-limit-truncate') return '硬限制 · 截断';
  if (reason === 'tool-compression') return '工具输出压缩';
  if (reason === 'tool-pruning') return '工具输出裁剪';
  if (reason === 'hard-limit-target-unreachable') return '硬限制 · 目标不可达';
  return reason;
}

function tokenDelta(before: number, after: number): string {
  if (before <= 0) return '-';
  const saved = before - after;
  if (saved <= 0) return formatTokens(after);
  return `${formatTokens(after)} (-${formatTokens(saved)})`;
}

export default function CacheMonitoring() {
  return <CacheMonitoringContent />;
}

function CacheMonitoringContent() {
  const server = useServer();
  const [stats, setStats] = createSignal<OverallCacheStats | null>(null);
  const [loading, setLoading] = createSignal(true);
  const [error, setError] = createSignal<string | null>(null);
  const [timeRange, setTimeRange] = createSignal<'today' | 'week' | 'month' | 'all'>('week');

  const loadStats = async () => {
    setLoading(true);
    setError(null);
    try {
      const data = await getOverallCacheStats(timeRange());
      setStats(data);
    } catch (err: any) {
      setError(err.message || '加载统计数据失败');
    } finally {
      setLoading(false);
    }
  };

  createEffect(() => {
    timeRange();
    void loadStats();
  });

  return (
    <div class="app-page">
      <SessionSidebar />
      <div class="flex flex-1 min-w-0 min-h-0">
        <div class="app-main bg-[color:var(--bg-base)] relative flex-1 min-w-0">
          <MobileHeader title="缓存监控" />
          <div class="flex-1 min-h-0 overflow-auto p-4 sm:p-6">
            <div class="max-w-7xl mx-auto">
        {/* Header */}
        <div class="flex flex-col sm:flex-row sm:items-center sm:justify-between gap-3 mb-4 sm:mb-6">
          <div>
            <h1 class="text-xl sm:text-2xl font-bold text-[color:var(--fg-default)]">缓存与压缩监控</h1>
            <p class="text-xs sm:text-sm text-[color:var(--fg-muted)] mt-1">
              KV Cache 命中率、Token 用量与上下文压缩事件
            </p>
          </div>

          {/* Time Range Selector */}
          <div class="flex gap-1.5 sm:gap-2 overflow-x-auto hide-scrollbar shrink-0">
            {(['today', 'week', 'month', 'all'] as const).map((range) => (
              <button
                class={`px-3 sm:px-4 py-1.5 sm:py-2 rounded-lg text-xs sm:text-sm font-medium transition-colors whitespace-nowrap ${
                  timeRange() === range
                    ? 'bg-[color:var(--accent-primary)] text-white'
                    : 'bg-[color:var(--bg-secondary)] text-[color:var(--fg-default)] hover:bg-[color:var(--bg-tertiary)]'
                }`}
                onClick={() => setTimeRange(range)}
              >
                {formatTimeRange(range)}
              </button>
            ))}
          </div>
        </div>

        {loading() && (
          <div class="flex items-center justify-center py-12">
            <div class="animate-spin rounded-full h-8 w-8 border-b-2 border-[color:var(--accent-primary)]"></div>
          </div>
        )}

        {error() && (
          <div class="bg-red-50 dark:bg-red-900/20 border border-red-200 dark:border-red-800 rounded-lg p-4 text-red-700 dark:text-red-400">
            {error()}
          </div>
        )}

        {!loading() && !error() && stats() && (
          <div class="space-y-6">
            {/* Overview Cards (全部时间累计，不随上方时间范围变化) */}
            <div class="text-[11px] sm:text-xs text-[color:var(--fg-muted)] -mb-4">总统计为全部时间累计；上方时间范围仅作用于下方明细、排行与压缩事件</div>
            <div class="grid grid-cols-2 lg:grid-cols-5 gap-3 sm:gap-4">
              {/* Total Requests */}
              <div class="bg-[color:var(--bg-card)] border border-[color:var(--border-default)] rounded-xl p-3 sm:p-5">
                <div class="text-xs sm:text-sm text-[color:var(--fg-muted)] mb-1">总请求数</div>
                <div class="text-xl sm:text-3xl font-bold text-[color:var(--fg-default)]">
                  {formatTokens(stats()!.allTime.totalRequests)}
                </div>
                <div class="text-[10px] sm:text-xs text-[color:var(--fg-muted)] mt-1 sm:mt-2">
                  {stats()!.allTime.totalSessions} 个会话
                </div>
              </div>

              {/* Cache Read absolute */}
              <div class="bg-[color:var(--bg-card)] border border-[color:var(--border-default)] rounded-xl p-3 sm:p-5">
                <div class="text-xs sm:text-sm text-[color:var(--fg-muted)] mb-1">缓存读取 (API)</div>
                <div class="text-xl sm:text-3xl font-bold text-blue-600 dark:text-blue-400">
                  {formatTokens(stats()!.allTime.totalCacheRead)}
                </div>
                <div class="text-[10px] sm:text-xs text-[color:var(--fg-muted)] mt-1 sm:mt-2">
                  输入: {formatTokens(stats()!.allTime.totalInputTokens)}
                </div>
              </div>

              {/* Cache Hit Rate (weighted) */}
              <div class="bg-[color:var(--bg-card)] border border-[color:var(--border-default)] rounded-xl p-3 sm:p-5">
                <div class="text-xs sm:text-sm text-[color:var(--fg-muted)] mb-1">加权命中率</div>
                <div class={`text-xl sm:text-3xl font-bold ${
                  stats()!.allTime.avgCacheHitRate >= 0.7 
                    ? 'text-green-600 dark:text-green-400' 
                    : stats()!.allTime.avgCacheHitRate >= 0.4 
                      ? 'text-yellow-600 dark:text-yellow-400'
                      : 'text-red-600 dark:text-red-400'
                }`}>
                  {formatPercent(stats()!.allTime.avgCacheHitRate)}
                </div>
                <div class="text-[10px] sm:text-xs text-[color:var(--fg-muted)] mt-1 sm:mt-2">
                  ΣcacheRead / Σinput
                </div>
              </div>

              {/* Total Tokens */}
              <div class="bg-[color:var(--bg-card)] border border-[color:var(--border-default)] rounded-xl p-3 sm:p-5">
                <div class="text-xs sm:text-sm text-[color:var(--fg-muted)] mb-1">总Token用量</div>
                <div class="text-xl sm:text-3xl font-bold text-[color:var(--fg-default)]">
                  {formatTokens(stats()!.allTime.totalInputTokens + stats()!.allTime.totalOutputTokens)}
                </div>
                <div class="text-[10px] sm:text-xs text-[color:var(--fg-muted)] mt-1 sm:mt-2">
                  输入: {formatTokens(stats()!.allTime.totalInputTokens)} | 输出: {formatTokens(stats()!.allTime.totalOutputTokens)}
                </div>
              </div>

              {/* Context Compactions */}
              <div class="bg-[color:var(--bg-card)] border border-[color:var(--border-default)] rounded-xl p-3 sm:p-5 col-span-2 lg:col-span-1">
                <div class="text-xs sm:text-sm text-[color:var(--fg-muted)] mb-1">上下文压缩</div>
                <div class="text-xl sm:text-3xl font-bold text-amber-600 dark:text-amber-400">
                  {stats()!.allTime.totalCompactions ?? 0}
                </div>
                <div class="text-[10px] sm:text-xs text-[color:var(--fg-muted)] mt-1 sm:mt-2">
                  {stats()!.allTime.compactionSessions ?? 0} 个会话发生过压缩
                </div>
              </div>
            </div>

            {/* Cache Statistics Detail */}
            <div class="bg-[color:var(--bg-card)] border border-[color:var(--border-default)] rounded-xl p-4 sm:p-6">
              <h2 class="text-base sm:text-lg font-semibold text-[color:var(--fg-default)] mb-3 sm:mb-4">缓存统计详情 <span class="text-xs font-normal text-[color:var(--fg-muted)] ml-1">（全部时间累计）</span></h2>
              <div class="grid grid-cols-1 sm:grid-cols-3 gap-4 sm:gap-6">
                <div>
                  <div class="text-xs sm:text-sm text-[color:var(--fg-muted)] mb-1">缓存读取 (Cache Read)</div>
                  <div class="text-lg sm:text-2xl font-bold text-blue-600 dark:text-blue-400">
                    {formatTokens(stats()!.allTime.totalCacheRead)}
                  </div>
                  <div class="text-[10px] sm:text-xs text-[color:var(--fg-muted)] mt-1">
                    命中率: {formatPercent(stats()!.allTime.totalCacheRead / (stats()!.allTime.totalInputTokens || 1))}
                  </div>
                </div>
                <div>
                  <div class="text-xs sm:text-sm text-[color:var(--fg-muted)] mb-1">缓存写入 (Cache Write)</div>
                  <div class="text-lg sm:text-2xl font-bold text-purple-600 dark:text-purple-400">
                    {formatTokens(stats()!.allTime.totalCacheWrite)}
                  </div>
                  <div class="text-[10px] sm:text-xs text-[color:var(--fg-muted)] mt-1">
                    首次请求时建立缓存
                  </div>
                </div>
                <div>
                  <div class="text-xs sm:text-sm text-[color:var(--fg-muted)] mb-1">未命中 (Cache Miss)</div>
                  <div class="text-lg sm:text-2xl font-bold text-orange-600 dark:text-orange-400">
                    {formatTokens(stats()!.allTime.totalInputTokens - stats()!.allTime.totalCacheRead)}
                  </div>
                  <div class="text-[10px] sm:text-xs text-[color:var(--fg-muted)] mt-1">
                    需要重新计算
                  </div>
                </div>
              </div>
            </div>

            {/* Top Models */}
            <div class="bg-[color:var(--bg-card)] border border-[color:var(--border-default)] rounded-xl p-4 sm:p-6">
              <h2 class="text-base sm:text-lg font-semibold text-[color:var(--fg-default)] mb-3 sm:mb-4">模型使用排行</h2>
              <div class="overflow-x-auto">
                <table class="w-full min-w-[820px]">
                  <thead>
                    <tr class="border-b border-[color:var(--border-default)]">
                      <th class="text-left py-2 sm:py-3 px-3 sm:px-4 text-xs sm:text-sm font-medium text-[color:var(--fg-muted)]">模型</th>
                      <th class="text-right py-2 sm:py-3 px-3 sm:px-4 text-xs sm:text-sm font-medium text-[color:var(--fg-muted)]">上下文</th>
                      <th class="text-right py-2 sm:py-3 px-3 sm:px-4 text-xs sm:text-sm font-medium text-[color:var(--fg-muted)]">请求数</th>
                      <th class="text-right py-2 sm:py-3 px-3 sm:px-4 text-xs sm:text-sm font-medium text-[color:var(--fg-muted)]">输入</th>
                      <th class="text-right py-2 sm:py-3 px-3 sm:px-4 text-xs sm:text-sm font-medium text-[color:var(--fg-muted)]">输出</th>
                      <th class="text-right py-2 sm:py-3 px-3 sm:px-4 text-xs sm:text-sm font-medium text-[color:var(--fg-muted)]">缓存</th>
                      <th class="text-right py-2 sm:py-3 px-3 sm:px-4 text-xs sm:text-sm font-medium text-[color:var(--fg-muted)]">思考</th>
                      <th class="text-right py-2 sm:py-3 px-3 sm:px-4 text-xs sm:text-sm font-medium text-[color:var(--fg-muted)]">缓存命中率</th>
                    </tr>
                  </thead>
                  <tbody>
                    {(stats()!.topModels ?? []).map((model) => (
                      <tr class="border-b border-[color:var(--border-subtle)] hover:bg-[color:var(--bg-secondary)]">
                        <td class="py-2 sm:py-3 px-3 sm:px-4 text-xs sm:text-sm text-[color:var(--fg-default)]">
                          <div class="font-medium">{model.model.split('/').pop()}</div>
                          <Show when={model.model.includes('/')}>
                            <div class="text-[10px] sm:text-xs text-[color:var(--fg-muted)] truncate max-w-[200px]" title={model.model}>
                              {model.model}
                            </div>
                          </Show>
                        </td>
                        <td class="py-2 sm:py-3 px-3 sm:px-4 text-xs sm:text-sm text-right text-[color:var(--fg-default)]">
                          <div class="font-medium" title={model.contextWindowTokens ? `${model.contextWindowTokens.toLocaleString()} tokens` : undefined}>
                            {formatContextWindow(model.contextWindowTokens)}
                          </div>
                          <Show when={model.contextWindowSource}>
                            <div class="text-[10px] sm:text-xs text-[color:var(--fg-muted)]">
                              {model.contextWindowSource}
                            </div>
                          </Show>
                        </td>
                        <td class="py-2 sm:py-3 px-3 sm:px-4 text-xs sm:text-sm text-right text-[color:var(--fg-default)]">
                          {formatTokens(model.requestCount)}
                        </td>
                        <td class="py-2 sm:py-3 px-3 sm:px-4 text-xs sm:text-sm text-right text-[color:var(--fg-default)]">
                          {formatTokens(model.totalInputTokens)}
                        </td>
                        <td class="py-2 sm:py-3 px-3 sm:px-4 text-xs sm:text-sm text-right text-[color:var(--fg-default)]">
                          {formatTokens(model.totalOutputTokens)}
                        </td>
                        <td class="py-2 sm:py-3 px-3 sm:px-4 text-xs sm:text-sm text-right text-[color:var(--fg-default)]">
                          {formatTokens(model.totalCacheRead)}
                        </td>
                        <td class="py-2 sm:py-3 px-3 sm:px-4 text-xs sm:text-sm text-right text-[color:var(--fg-default)]">
                          {formatTokens(model.totalReasoningTokens)}
                        </td>
                        <td class="py-2 sm:py-3 px-3 sm:px-4 text-xs sm:text-sm text-right">
                          <span class={`font-medium ${
                            model.cacheHitRate >= 0.7 
                              ? 'text-green-600 dark:text-green-400' 
                              : model.cacheHitRate >= 0.4 
                                ? 'text-yellow-600 dark:text-yellow-400'
                                : 'text-red-600 dark:text-red-400'
                          }`}>
                            {formatPercent(model.cacheHitRate)}
                          </span>
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            </div>

            {/* Per-Session Compaction */}
            <div class="bg-[color:var(--bg-card)] border border-[color:var(--border-default)] rounded-xl p-4 sm:p-6">
              <h2 class="text-base sm:text-lg font-semibold text-[color:var(--fg-default)] mb-1">上下文压缩（按会话）</h2>
              <p class="text-xs sm:text-sm text-[color:var(--fg-muted)] mb-3 sm:mb-4">
                当对话接近模型上下文窗口时会自动压缩历史；下方按会话汇总压缩次数与最近事件。
              </p>
              {(stats()!.compactionSessions ?? []).length === 0 ? (
                <div class="text-sm text-[color:var(--fg-muted)] py-6 text-center">
                  所选时间范围内暂无压缩记录
                </div>
              ) : (
                <div class="overflow-x-auto space-y-4">
                  {(stats()!.compactionSessions ?? []).map((sess) => (
                    <div class="border border-[color:var(--border-subtle)] rounded-lg overflow-hidden">
                      <div class="flex flex-wrap items-center gap-x-4 gap-y-2 px-3 sm:px-4 py-3 bg-[color:var(--bg-secondary)]">
                        <div class="font-medium text-sm text-[color:var(--fg-default)] max-w-[240px] truncate" title={sess.title}>
                          {sess.title || sess.sessionId.slice(0, 8)}
                        </div>
                        <span class={`inline-flex items-center px-2 py-0.5 rounded-full text-[10px] sm:text-xs font-medium ${
                          sess.sessionType === 'plan'
                            ? 'bg-purple-100 dark:bg-purple-900/30 text-purple-700 dark:text-purple-300'
                            : 'bg-blue-100 dark:bg-blue-900/30 text-blue-700 dark:text-blue-300'
                        }`}>
                          {sessionTypeLabel(sess.sessionType)}
                        </span>
                        <span class="text-xs text-[color:var(--fg-muted)]">
                          压缩 {sess.totalCompactions} 次
                        </span>
                        <span class="text-xs text-[color:var(--fg-muted)]">
                          最近: {formatTimestamp(sess.lastCompactionAt)}
                        </span>
                        <span class="text-xs text-[color:var(--fg-muted)] truncate max-w-[280px]" title={sess.lastReason}>
                          {compactionReasonLabel(sess.lastReason)}
                        </span>
                        {sess.hasSummary && (
                          <span class="text-xs text-amber-600 dark:text-amber-400">
                            摘要 {sess.summaryLength.toLocaleString()} 字符
                          </span>
                        )}
                      </div>
                      <table class="w-full min-w-[560px]">
                        <thead>
                          <tr class="border-b border-[color:var(--border-default)]">
                            <th class="text-left py-2 px-3 sm:px-4 text-xs font-medium text-[color:var(--fg-muted)]">时间</th>
                            <th class="text-left py-2 px-3 sm:px-4 text-xs font-medium text-[color:var(--fg-muted)]">原因</th>
                            <th class="text-right py-2 px-3 sm:px-4 text-xs font-medium text-[color:var(--fg-muted)]">消息数</th>
                            <th class="text-right py-2 px-3 sm:px-4 text-xs font-medium text-[color:var(--fg-muted)]">Token 估算</th>
                          </tr>
                        </thead>
                        <tbody>
                          {(sess.recentEvents || []).map((ev) => (
                            <tr class="border-b border-[color:var(--border-subtle)] hover:bg-[color:var(--bg-secondary)]/50">
                              <td class="py-2 px-3 sm:px-4 text-xs text-[color:var(--fg-default)] whitespace-nowrap">
                                {formatTimestamp(ev.timestamp)}
                              </td>
                              <td class="py-2 px-3 sm:px-4 text-xs text-[color:var(--fg-muted)]">
                                {compactionReasonLabel(ev.reason)}
                              </td>
                              <td class="py-2 px-3 sm:px-4 text-xs text-right text-[color:var(--fg-default)]">
                                {ev.messagesBefore} → {ev.messagesAfter}
                              </td>
                              <td class="py-2 px-3 sm:px-4 text-xs text-right text-[color:var(--fg-default)]">
                                {tokenDelta(ev.tokensBefore, ev.tokensAfter)}
                              </td>
                            </tr>
                          ))}
                        </tbody>
                      </table>
                    </div>
                  ))}
                </div>
              )}
            </div>

            {/* Per-Session Consumption */}
            <div class="bg-[color:var(--bg-card)] border border-[color:var(--border-default)] rounded-xl p-4 sm:p-6">
              <h2 class="text-base sm:text-lg font-semibold text-[color:var(--fg-default)] mb-3 sm:mb-4">会话消耗明细</h2>
              <div class="overflow-x-auto">
                <table class="w-full min-w-[760px]">
                  <thead>
                    <tr class="border-b border-[color:var(--border-default)]">
                      <th class="text-left py-2 sm:py-3 px-3 sm:px-4 text-xs sm:text-sm font-medium text-[color:var(--fg-muted)]">会话</th>
                      <th class="text-left py-2 sm:py-3 px-3 sm:px-4 text-xs sm:text-sm font-medium text-[color:var(--fg-muted)]">类型</th>
                      <th class="text-left py-2 sm:py-3 px-3 sm:px-4 text-xs sm:text-sm font-medium text-[color:var(--fg-muted)]">模型</th>
                      <th class="text-right py-2 sm:py-3 px-3 sm:px-4 text-xs sm:text-sm font-medium text-[color:var(--fg-muted)]">请求数</th>
                      <th class="text-right py-2 sm:py-3 px-3 sm:px-4 text-xs sm:text-sm font-medium text-[color:var(--fg-muted)]">输入</th>
                      <th class="text-right py-2 sm:py-3 px-3 sm:px-4 text-xs sm:text-sm font-medium text-[color:var(--fg-muted)]">输出</th>
                      <th class="text-right py-2 sm:py-3 px-3 sm:px-4 text-xs sm:text-sm font-medium text-[color:var(--fg-muted)]">缓存</th>
                      <th class="text-right py-2 sm:py-3 px-3 sm:px-4 text-xs sm:text-sm font-medium text-[color:var(--fg-muted)]">思考</th>
                      <th class="text-right py-2 sm:py-3 px-3 sm:px-4 text-xs sm:text-sm font-medium text-[color:var(--fg-muted)]">缓存命中率</th>
                    </tr>
                  </thead>
                  <tbody>
                    {(stats()!.sessions || []).map((sess) => (
                      <tr class="border-b border-[color:var(--border-subtle)] hover:bg-[color:var(--bg-secondary)]">
                        <td class="py-2 sm:py-3 px-3 sm:px-4 text-xs sm:text-sm text-[color:var(--fg-default)] max-w-[200px] truncate" title={sess.title}>
                          {sess.title || sess.sessionId.slice(0, 8)}
                        </td>
                        <td class="py-2 sm:py-3 px-3 sm:px-4 text-xs sm:text-sm">
                          <span class={`inline-flex items-center px-2 py-0.5 rounded-full text-[10px] sm:text-xs font-medium ${
                            sess.sessionType === 'plan'
                              ? 'bg-purple-100 dark:bg-purple-900/30 text-purple-700 dark:text-purple-300'
                              : 'bg-blue-100 dark:bg-blue-900/30 text-blue-700 dark:text-blue-300'
                          }`}>
                            {sessionTypeLabel(sess.sessionType)}
                          </span>
                        </td>
                        <td class="py-2 sm:py-3 px-3 sm:px-4 text-xs sm:text-sm text-[color:var(--fg-muted)]">
                          {sess.model ? sess.model.split('/').pop() : '-'}
                        </td>
                        <td class="py-2 sm:py-3 px-3 sm:px-4 text-xs sm:text-sm text-right text-[color:var(--fg-default)]">
                          {sess.totalRequests}
                        </td>
                        <td class="py-2 sm:py-3 px-3 sm:px-4 text-xs sm:text-sm text-right text-[color:var(--fg-default)]">
                          {formatTokens(sess.totalInputTokens)}
                        </td>
                        <td class="py-2 sm:py-3 px-3 sm:px-4 text-xs sm:text-sm text-right text-[color:var(--fg-default)]">
                          {formatTokens(sess.totalOutputTokens)}
                        </td>
                        <td class="py-2 sm:py-3 px-3 sm:px-4 text-xs sm:text-sm text-right text-[color:var(--fg-default)]">
                          {formatTokens(sess.totalCacheRead)}
                        </td>
                        <td class="py-2 sm:py-3 px-3 sm:px-4 text-xs sm:text-sm text-right text-[color:var(--fg-default)]">
                          {formatTokens(sess.totalReasoningTokens)}
                        </td>
                        <td class="py-2 sm:py-3 px-3 sm:px-4 text-xs sm:text-sm text-right">
                          <span class={`font-medium ${
                            sess.avgCacheHitRate >= 0.7
                              ? 'text-green-600 dark:text-green-400'
                              : sess.avgCacheHitRate >= 0.4
                                ? 'text-yellow-600 dark:text-yellow-400'
                                : 'text-red-600 dark:text-red-400'
                          }`}>
                            {formatPercent(sess.avgCacheHitRate)}
                          </span>
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            </div>

          </div>
        )}
            </div>
          </div>
        </div>
      </div>
    </div>
  );
}
