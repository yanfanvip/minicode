import { createSignal, createEffect } from 'solid-js';
import { useServer } from '../context/server';
import { getOverallCacheStats, OverallCacheStats } from '../api/client';
import SessionSidebar from '../components/session-sidebar';
import MobileHeader from '../components/mobile-header';

function formatTokens(n: number): string {
  if (n >= 1_000_000) return `${(n / 1_000_000).toFixed(2)}M`;
  if (n >= 1_000) return `${(n / 1_000).toFixed(2)}K`;
  return String(n);
}

function formatCost(cost: number): string {
  if (cost < 0.01) return `$${cost.toFixed(4)}`;
  if (cost < 1) return `$${cost.toFixed(3)}`;
  return `$${cost.toFixed(2)}`;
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
    loadStats();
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
            <h1 class="text-xl sm:text-2xl font-bold text-[color:var(--fg-default)]">KV Cache 监控</h1>
            <p class="text-xs sm:text-sm text-[color:var(--fg-muted)] mt-1">
              实时监控缓存命中率和Token使用情况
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
            {/* Overview Cards */}
            <div class="grid grid-cols-2 lg:grid-cols-4 gap-3 sm:gap-4">
              {/* Total Requests */}
              <div class="bg-[color:var(--bg-card)] border border-[color:var(--border-default)] rounded-xl p-3 sm:p-5">
                <div class="text-xs sm:text-sm text-[color:var(--fg-muted)] mb-1">总请求数</div>
                <div class="text-xl sm:text-3xl font-bold text-[color:var(--fg-default)]">
                  {formatTokens(stats()!.totalRequests)}
                </div>
                <div class="text-[10px] sm:text-xs text-[color:var(--fg-muted)] mt-1 sm:mt-2">
                  {stats()!.totalSessions} 个会话
                </div>
              </div>

              {/* Cache Hit Rate */}
              <div class="bg-[color:var(--bg-card)] border border-[color:var(--border-default)] rounded-xl p-3 sm:p-5">
                <div class="text-xs sm:text-sm text-[color:var(--fg-muted)] mb-1">平均缓存命中率</div>
                <div class={`text-xl sm:text-3xl font-bold ${
                  stats()!.avgCacheHitRate >= 0.7 
                    ? 'text-green-600 dark:text-green-400' 
                    : stats()!.avgCacheHitRate >= 0.4 
                      ? 'text-yellow-600 dark:text-yellow-400'
                      : 'text-red-600 dark:text-red-400'
                }`}>
                  {formatPercent(stats()!.avgCacheHitRate)}
                </div>
                <div class="text-[10px] sm:text-xs text-[color:var(--fg-muted)] mt-1 sm:mt-2">
                  目标: ≥70%
                </div>
              </div>

              {/* Total Tokens */}
              <div class="bg-[color:var(--bg-card)] border border-[color:var(--border-default)] rounded-xl p-3 sm:p-5">
                <div class="text-xs sm:text-sm text-[color:var(--fg-muted)] mb-1">总Token用量</div>
                <div class="text-xl sm:text-3xl font-bold text-[color:var(--fg-default)]">
                  {formatTokens(stats()!.totalInputTokens + stats()!.totalOutputTokens)}
                </div>
                <div class="text-[10px] sm:text-xs text-[color:var(--fg-muted)] mt-1 sm:mt-2">
                  输入: {formatTokens(stats()!.totalInputTokens)} | 输出: {formatTokens(stats()!.totalOutputTokens)}
                </div>
              </div>

              {/* Total Cost */}
              <div class="bg-[color:var(--bg-card)] border border-[color:var(--border-default)] rounded-xl p-3 sm:p-5">
                <div class="text-xs sm:text-sm text-[color:var(--fg-muted)] mb-1">总成本</div>
                <div class="text-xl sm:text-3xl font-bold text-[color:var(--fg-default)]">
                  {formatCost(stats()!.totalCost)}
                </div>
                <div class="text-[10px] sm:text-xs text-[color:var(--fg-muted)] mt-1 sm:mt-2">
                  缓存节省: {formatCost(stats()!.totalCost * stats()!.avgCacheHitRate * 0.5)}
                </div>
              </div>
            </div>

            {/* Cache Statistics Detail */}
            <div class="bg-[color:var(--bg-card)] border border-[color:var(--border-default)] rounded-xl p-4 sm:p-6">
              <h2 class="text-base sm:text-lg font-semibold text-[color:var(--fg-default)] mb-3 sm:mb-4">缓存统计详情</h2>
              <div class="grid grid-cols-1 sm:grid-cols-3 gap-4 sm:gap-6">
                <div>
                  <div class="text-xs sm:text-sm text-[color:var(--fg-muted)] mb-1">缓存读取 (Cache Read)</div>
                  <div class="text-lg sm:text-2xl font-bold text-blue-600 dark:text-blue-400">
                    {formatTokens(stats()!.totalCacheRead)}
                  </div>
                  <div class="text-[10px] sm:text-xs text-[color:var(--fg-muted)] mt-1">
                    命中率: {formatPercent(stats()!.totalCacheRead / (stats()!.totalInputTokens || 1))}
                  </div>
                </div>
                <div>
                  <div class="text-xs sm:text-sm text-[color:var(--fg-muted)] mb-1">缓存写入 (Cache Write)</div>
                  <div class="text-lg sm:text-2xl font-bold text-purple-600 dark:text-purple-400">
                    {formatTokens(stats()!.totalCacheWrite)}
                  </div>
                  <div class="text-[10px] sm:text-xs text-[color:var(--fg-muted)] mt-1">
                    首次请求时建立缓存
                  </div>
                </div>
                <div>
                  <div class="text-xs sm:text-sm text-[color:var(--fg-muted)] mb-1">未命中 (Cache Miss)</div>
                  <div class="text-lg sm:text-2xl font-bold text-orange-600 dark:text-orange-400">
                    {formatTokens(stats()!.totalInputTokens - stats()!.totalCacheRead)}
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
                <table class="w-full min-w-[400px]">
                  <thead>
                    <tr class="border-b border-[color:var(--border-default)]">
                      <th class="text-left py-2 sm:py-3 px-3 sm:px-4 text-xs sm:text-sm font-medium text-[color:var(--fg-muted)]">模型</th>
                      <th class="text-right py-2 sm:py-3 px-3 sm:px-4 text-xs sm:text-sm font-medium text-[color:var(--fg-muted)]">请求数</th>
                      <th class="text-right py-2 sm:py-3 px-3 sm:px-4 text-xs sm:text-sm font-medium text-[color:var(--fg-muted)]">缓存命中率</th>
                      <th class="text-right py-2 sm:py-3 px-3 sm:px-4 text-xs sm:text-sm font-medium text-[color:var(--fg-muted)]">总成本</th>
                    </tr>
                  </thead>
                  <tbody>
                    {stats()!.topModels.map((model) => (
                      <tr class="border-b border-[color:var(--border-subtle)] hover:bg-[color:var(--bg-secondary)]">
                        <td class="py-2 sm:py-3 px-3 sm:px-4 text-xs sm:text-sm text-[color:var(--fg-default)]">
                          {model.model.split('/').pop()}
                        </td>
                        <td class="py-2 sm:py-3 px-3 sm:px-4 text-xs sm:text-sm text-right text-[color:var(--fg-default)]">
                          {formatTokens(model.requestCount)}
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
                        <td class="py-2 sm:py-3 px-3 sm:px-4 text-xs sm:text-sm text-right text-[color:var(--fg-default)]">
                          {formatCost(model.totalCost)}
                        </td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            </div>

            {/* Hourly Distribution */}
            <div class="bg-[color:var(--bg-card)] border border-[color:var(--border-default)] rounded-xl p-4 sm:p-6">
              <h2 class="text-base sm:text-lg font-semibold text-[color:var(--fg-default)] mb-3 sm:mb-4">小时分布</h2>
              <div class="overflow-x-auto -mx-4 px-4 sm:mx-0 sm:px-0">
                <div class="h-48 sm:h-64 flex items-end gap-0.5 sm:gap-1 min-w-[600px] sm:min-w-0">
                  {Array.from({ length: 24 }, (_, hour) => {
                    const stat = stats()!.hourlyDistribution.find(h => h.hour === hour);
                    const count = stat?.requestCount || 0;
                    const hitRate = stat?.cacheHitRate || 0;
                    const maxCount = Math.max(...stats()!.hourlyDistribution.map(h => h.requestCount), 1);
                    const height = (count / maxCount) * 100;
                    
                    return (
                      <div class="flex-1 flex flex-col items-center gap-0.5 sm:gap-1 group relative">
                        {/* Tooltip */}
                        <div class="absolute bottom-full mb-2 hidden group-hover:block group-active:block bg-[color:var(--bg-elevated)] border border-[color:var(--border-default)] rounded-lg p-2 text-[10px] sm:text-xs whitespace-nowrap z-10">
                          <div>{hour}:00 - {hour}:59</div>
                          <div>请求: {count}</div>
                          <div>命中率: {formatPercent(hitRate)}</div>
                        </div>
                        
                        <div 
                          class={`w-full rounded-t transition-all ${
                            hitRate >= 0.7 
                              ? 'bg-green-500 dark:bg-green-600' 
                              : hitRate >= 0.4 
                                ? 'bg-yellow-500 dark:bg-yellow-600'
                                : 'bg-gray-400 dark:bg-gray-600'
                          }`}
                          style={{ height: `${Math.max(height, 2)}%` }}
                        />
                        <div class="text-[8px] sm:text-xs text-[color:var(--fg-muted)]">{hour}</div>
                      </div>
                    );
                  })}
                </div>
              </div>
              <div class="flex flex-wrap items-center justify-center gap-3 sm:gap-6 mt-3 sm:mt-4 text-[10px] sm:text-xs text-[color:var(--fg-muted)]">
                <div class="flex items-center gap-1.5 sm:gap-2">
                  <div class="w-2.5 h-2.5 sm:w-3 sm:h-3 rounded bg-green-500 dark:bg-green-600"></div>
                  <span>高命中率 (≥70%)</span>
                </div>
                <div class="flex items-center gap-1.5 sm:gap-2">
                  <div class="w-2.5 h-2.5 sm:w-3 sm:h-3 rounded bg-yellow-500 dark:bg-yellow-600"></div>
                  <span>中等命中率 (40-70%)</span>
                </div>
                <div class="flex items-center gap-1.5 sm:gap-2">
                  <div class="w-2.5 h-2.5 sm:w-3 sm:h-3 rounded bg-gray-400 dark:bg-gray-600"></div>
                  <span>低命中率 (&lt;40%)</span>
                </div>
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
