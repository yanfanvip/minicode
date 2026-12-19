import { Show, For, createSignal, onMount, createEffect } from 'solid-js';
import { useServer } from '../../context/server';
import {
  getMCPConfig,
  setMCPConfig,
  validateMCPConfig,
  refreshMCPConfig,
  type MCPConfig,
  type MCPServerStatus,
} from '../../api/client';
import {
  type MCPServerDraft,
  type MCPKeyValue,
  parseMCPRaw,
  serializeMCPDrafts,
  validateAllDrafts,
  emptyServerDraft,
  remoteExampleDraft,
  transportLabel,
  endpointSummary,
} from '../../lib/mcp-config';

type EditorMode = 'visual' | 'json';

export default function MCPSettings() {
  const server = useServer();

  return (
    <div class="page-shell">
      <header class="mb-10">
        <h1 class="text-2xl font-semibold tracking-tight text-zinc-50">MCP 工具</h1>
        <p class="text-[13px] text-zinc-500 mt-1.5">
          可视化配置 MCP 服务器，支持<strong class="text-zinc-400 font-normal">本地 stdio</strong>与
          <strong class="text-zinc-400 font-normal"> 远程 SSE/HTTP</strong>（与 Cursor <code class="font-mono bg-zinc-800 px-1 rounded">mcp.json</code> 兼容）。
          连接服务器后抓取 instructions 注入系统提示词（工具 schema 不注入，按需查询）。
        </p>
      </header>

      <div class="space-y-6">
        <Card title="工作区" description="MCP 为全局配置，保存在 .global/mcp.json（或 --data-dir 指定目录）。">
          <Row label="目录">
            <span class="font-mono text-[12px] text-zinc-200 break-all text-right">
              {server.directory() || '—'}
            </span>
          </Row>
        </Card>

        <Card title="MCP 服务器" description="连接按需建立，未使用时不保持连接（空闲 5 分钟自动断开）；列表展示已抓取/手写的 instructions，点击「编辑」可修改配置。">
          <MCPConfigEditor />
        </Card>
      </div>
    </div>
  );
}

function MCPConfigEditor() {
  const [viewMode, setViewMode] = createSignal<EditorMode>('visual');
  const [drafts, setDrafts] = createSignal<MCPServerDraft[]>([]);
  const [expandedId, setExpandedId] = createSignal<string | null>(null);
  const [toolsOpenId, setToolsOpenId] = createSignal<string | null>(null);
  const [showAllTools, setShowAllTools] = createSignal(false);
  const [showClientHelp, setShowClientHelp] = createSignal(false);
  const [search, setSearch] = createSignal('');
  const [raw, setRaw] = createSignal('');
  const [globalPath, setGlobalPath] = createSignal('');
  const [servers, setServers] = createSignal<MCPServerStatus[]>([]);
  const [connected, setConnected] = createSignal(false);
  const [toolCount, setToolCount] = createSignal(0);
  const [loading, setLoading] = createSignal(true);
  const [saving, setSaving] = createSignal(false);
  const [validating, setValidating] = createSignal(false);
  const [refreshing, setRefreshing] = createSignal(false);
  const [refreshingId, setRefreshingId] = createSignal<string | null>(null);
  const [error, setError] = createSignal('');
  const [saveError, setSaveError] = createSignal('');
  const [validateResult, setValidateResult] = createSignal<{ ok: boolean; toolCount?: number; error?: string } | null>(null);
  const [refreshResult, setRefreshResult] = createSignal<{ ok: boolean; toolCount?: number; error?: string } | null>(null);
  const [syncingFromRaw, setSyncingFromRaw] = createSignal(false);

  const applyResponse = (cfg: MCPConfig) => {
    if (cfg.raw != null) {
      setRaw(cfg.raw);
      try {
        setDrafts(parseMCPRaw(cfg.raw));
      } catch {
        /* keep previous drafts */
      }
    }
    if (cfg.globalConfigPath) setGlobalPath(cfg.globalConfigPath);
    setServers(cfg.servers ?? []);
    setConnected(!!cfg.connected);
    setToolCount(cfg.toolCount ?? 0);
    if (cfg.error) setSaveError(cfg.error);
    else setSaveError('');
  };

  onMount(async () => {
    try {
      applyResponse(await getMCPConfig());
    } catch (e: any) {
      setError(e.message || '加载 MCP 配置失败');
    } finally {
      setLoading(false);
    }
  });

  createEffect(() => {
    if (viewMode() !== 'visual' || syncingFromRaw()) return;
    try {
      const next = serializeMCPDrafts(drafts());
      setRaw(next);
    } catch {
      /* ignore */
    }
  });

  const switchToJson = () => {
    const err = validateAllDrafts(drafts());
    if (err) {
      setSaveError(err);
      return;
    }
    setRaw(serializeMCPDrafts(drafts()));
    setViewMode('json');
    setSaveError('');
  };

  const switchToVisual = () => {
    setSyncingFromRaw(true);
    try {
      setDrafts(parseMCPRaw(raw()));
      setViewMode('visual');
      setSaveError('');
    } catch (e: any) {
      setSaveError(e.message || '无法解析 JSON，请修正后再切换可视化模式');
    } finally {
      setSyncingFromRaw(false);
    }
  };

  const handleSave = async () => {
    const payloadRaw = viewMode() === 'visual' ? serializeMCPDrafts(drafts()) : raw();
    if (viewMode() === 'visual') {
      const err = validateAllDrafts(drafts());
      if (err) {
        setSaveError(err);
        return;
      }
    }
    setSaving(true);
    setSaveError('');
    setValidateResult(null);
    setRefreshResult(null);
    try {
      applyResponse(await setMCPConfig({ raw: payloadRaw }));
    } catch (e: any) {
      setSaveError(e.message || '保存失败');
    } finally {
      setSaving(false);
    }
  };

  const handleValidate = async () => {
    const payloadRaw = viewMode() === 'visual' ? serializeMCPDrafts(drafts()) : raw();
    if (viewMode() === 'visual') {
      const err = validateAllDrafts(drafts());
      if (err) {
        setValidateResult({ ok: false, error: err });
        return;
      }
    }
    setValidating(true);
    setValidateResult(null);
    try {
      const result = await validateMCPConfig({ raw: payloadRaw });
      setValidateResult(result);
      if (result.servers) setServers(result.servers);
    } catch (e: any) {
      setValidateResult({ ok: false, error: e.message || '测试失败' });
    } finally {
      setValidating(false);
    }
  };

  const handleRefresh = async () => {
    setRefreshing(true);
    setValidateResult(null);
    setRefreshResult(null);
    try {
      const result = await refreshMCPConfig();
      setRefreshResult(result);
      if (result.servers) setServers(result.servers);
      setToolCount(result.toolCount ?? 0);
    } catch (e: any) {
      setRefreshResult({ ok: false, error: e.message || '更新失败' });
    } finally {
      setRefreshing(false);
    }
  };

  const handleRefreshOne = async (id: string) => {
    setRefreshing(true);
    setRefreshingId(id);
    setValidateResult(null);
    setRefreshResult(null);
    try {
      const result = await refreshMCPConfig(id);
      setRefreshResult(result);
      if (result.servers) setServers(result.servers);
      setToolCount(result.toolCount ?? 0);
    } catch (e: any) {
      setRefreshResult({ ok: false, error: e.message || '更新失败' });
    } finally {
      setRefreshing(false);
      setRefreshingId(null);
    }
  };

  const updateDraft = (index: number, patch: Partial<MCPServerDraft>) => {
    setDrafts((prev) => prev.map((d, i) => (i === index ? { ...d, ...patch } : d)));
  };

  const addDraft = (template: MCPServerDraft) => {
    const base = { ...template, id: uniqueId(drafts(), template.id) };
    setDrafts((prev) => [...prev, base]);
    setExpandedId(base.id);
  };

  const removeDraft = (index: number) => {
    const id = drafts()[index]?.id;
    setDrafts((prev) => prev.filter((_, i) => i !== index));
    if (expandedId() === id) setExpandedId(null);
    if (toolsOpenId() === id) setToolsOpenId(null);
  };

  const statusFor = (id: string) => servers().find((s) => s.id === id);

  // 按搜索词过滤（名称 / 端点 / instructions）。
  const visibleRows = () => {
    const q = search().trim().toLowerCase();
    return drafts()
      .map((draft, index) => ({ draft, index }))
      .filter(({ draft }) => {
        if (!q) return true;
        const st = statusFor(draft.id);
        const haystack = [
          draft.id,
          transportLabel(draft),
          endpointSummary(draft),
          draft.instructions,
          st?.instructions || '',
        ]
          .join('\n')
          .toLowerCase();
        return haystack.includes(q);
      });
  };

  const statusBadge = (draft: MCPServerDraft, status?: MCPServerStatus) => {
    if (draft.disabled) return { text: '已禁用', dot: 'bg-zinc-600', cls: 'text-zinc-500' };
    if (status?.connected) return { text: '已连接', dot: 'bg-emerald-400', cls: 'text-emerald-400' };
    if (status?.cached) return { text: '已缓存', dot: 'bg-sky-400', cls: 'text-sky-400' };
    return { text: '未连接', dot: 'bg-red-400', cls: 'text-red-400' };
  };

  const effectiveInstructions = (draft: MCPServerDraft) => {
    const st = statusFor(draft.id);
    return {
      text: (st?.instructions || '').trim(),
      manual: !!draft.instructions.trim(),
      fromServer: (st?.serverInstructions || '').trim(),
    };
  };

  return (
    <Show when={!loading()} fallback={<LoadingState />}>
      <Show when={error()}>
        <Alert tone="error">{error()}</Alert>
      </Show>

      <div class="space-y-4">
        <Show when={saveError()}>
          <Alert tone="error">{saveError()}</Alert>
        </Show>

        <div class="flex flex-wrap items-center gap-2">
          <ModeTab active={viewMode() === 'visual'} onClick={() => (viewMode() === 'json' ? switchToVisual() : setViewMode('visual'))}>
            列表
          </ModeTab>
          <ModeTab active={viewMode() === 'json'} onClick={() => (viewMode() === 'visual' ? switchToJson() : setViewMode('json'))}>
            高级 JSON
          </ModeTab>
          <div class="flex-1" />
          <button type="button" onClick={() => setShowAllTools(!showAllTools())} class={secondaryBtnClass}>
            所有工具
          </button>
          <button type="button" onClick={() => addDraft(emptyServerDraft('mcp-server'))} class={primaryBtnClass}>
            + 添加 MCP 服务器
          </button>
          <button type="button" onClick={() => addDraft(remoteExampleDraft())} class={secondaryBtnClass}>
            + 远程服务器
          </button>
        </div>

        <Show when={showAllTools()}>
          <div class="rounded-lg border border-[color:var(--border-subtle)] bg-[color:var(--bg-elevated)] p-3 space-y-3">
            <div class="text-[12px] text-zinc-400">
              已缓存 {servers().filter((s) => s.cached).length} / {servers().filter((s) => !s.disabled).length} 台服务器的 {toolCount()} 个工具
              （不注入系统提示词，模型通过 mcp 网关工具按需查询）
            </div>
            <Show when={servers().length === 0}>
              <div class="text-[11px] text-zinc-600">尚未配置 MCP 服务器。</div>
            </Show>
            <For each={servers()}>
              {(s) => (
                <div>
                  <div class="text-[12px] font-medium text-zinc-200">
                    {s.id}
                    <span class="ml-1.5 text-[11px] font-normal text-zinc-500">{s.toolCount ?? 0} 个工具</span>
                  </div>
                  <div class="text-[11px] font-mono text-zinc-500 break-all mt-0.5">
                    {s.tools && s.tools.length > 0 ? s.tools.join(', ') : '（暂无缓存，点击刷新抓取）'}
                  </div>
                </div>
              )}
            </For>
          </div>
        </Show>

        <div class="rounded-lg border border-[color:var(--border-subtle)] bg-[color:var(--bg-elevated)] px-3 py-2">
          <button type="button" class="w-full flex items-center justify-between text-left text-[12px] text-zinc-400" onClick={() => setShowClientHelp(!showClientHelp())}>
            <span>连接客户端（mcp.json 配置说明）</span>
            <span class="text-zinc-500 text-[11px]">{showClientHelp() ? '▲' : '▼'}</span>
          </button>
          <Show when={showClientHelp()}>
            <div class="pt-2 space-y-2 text-[11px] text-zinc-500 leading-relaxed">
              <p>
                配置文件：<code class="font-mono text-zinc-400 break-all">{globalPath() || '.global/mcp.json'}</code>
                （与 Cursor / Claude Desktop 的 <code class="font-mono bg-zinc-800 px-1 rounded">mcp.json</code> 兼容）。
              </p>
              <pre class="font-mono text-[11px] text-zinc-400 bg-zinc-800/60 rounded-md px-2.5 py-2 overflow-x-auto">{`{
  "mcpServers": {
    "local": {
      "type": "stdio",
      "command": "npx",
      "args": ["-y", "some-mcp"],
      "instructions": "手写用法说明（可选，覆盖服务器返回）"
    },
    "remote": { "type": "http", "url": "https://example.com/mcp" }
  }
}`}</pre>
              <p>
                本地模式（stdio）启动子进程（command + args），Windows 推荐 <code class="font-mono bg-zinc-800 px-1 rounded">cmd /c npx -y package</code>；
                远程模式通过 URL 连接 SSE 或 Streamable HTTP，「自动」会先尝试 HTTP 再回退 SSE。
              </p>
              <p>
                三传输（stdio / HTTP / SSE）的行为一致：连接后抓取服务器 instructions 写入缓存并注入系统提示词，<strong class="text-zinc-400 font-medium">工具 schema 不注入</strong>（由 mcp 网关工具按需查询）。
                stdio 服务器通常不返回 instructions，可在编辑表单中手动填写。
              </p>
            </div>
          </Show>
        </div>

        <Show when={viewMode() === 'visual'} fallback={
          <div>
            <label class="text-[12px] font-medium text-zinc-300 mb-1.5 block">mcp.json（原始）</label>
            <textarea
              value={raw()}
              onInput={(e) => setRaw(e.currentTarget.value)}
              rows={18}
              spellcheck={false}
              class={textareaClass}
            />
          </div>
        }>
          <div class="space-y-3">
            <input
              type="text"
              value={search()}
              onInput={(e) => setSearch(e.currentTarget.value)}
              placeholder="筛选服务器（名称 / 传输 / 端点 / instructions）"
              class={inputClass}
            />

            <div class="overflow-x-auto rounded-lg border border-[color:var(--border-subtle)]">
              <table class="w-full text-[12px] border-collapse">
                <thead class="bg-[color:var(--bg-elevated)] text-zinc-500">
                  <tr>
                    <th class="text-left font-medium px-3 py-2 whitespace-nowrap">名称</th>
                    <th class="text-left font-medium px-3 py-2 whitespace-nowrap">传输</th>
                    <th class="text-left font-medium px-3 py-2">端点</th>
                    <th class="text-left font-medium px-3 py-2 whitespace-nowrap">状态</th>
                    <th class="text-right font-medium px-3 py-2 whitespace-nowrap">工具</th>
                    <th class="text-left font-medium px-3 py-2">instructions</th>
                    <th class="text-center font-medium px-3 py-2 whitespace-nowrap">已启用</th>
                    <th class="text-right font-medium px-3 py-2 whitespace-nowrap">操作</th>
                  </tr>
                </thead>
                <tbody>
                  <Show when={visibleRows().length === 0}>
                    <tr>
                      <td colSpan={8} class="px-3 py-8 text-center text-zinc-500">
                        {drafts().length === 0
                          ? '尚未配置 MCP 服务器。点击右上角「+ 添加 MCP 服务器」添加本地（stdio）或远程服务器。'
                          : '没有匹配筛选条件的服务器。'}
                      </td>
                    </tr>
                  </Show>
                  <For each={visibleRows()}>
                    {(row) => {
                      const draft = row.draft;
                      const st = () => statusFor(draft.id);
                      const badge = () => statusBadge(draft, st());
                      const ins = () => effectiveInstructions(draft);
                      const expanded = () => expandedId() === draft.id;
                      const toolsOpen = () => toolsOpenId() === draft.id;
                      return (
                        <>
                          <tr class="border-t border-[color:var(--border-subtle)] hover:bg-[color:var(--bg-hover)]">
                            <td class="px-3 py-2 align-top">
                              <div class="flex items-center gap-2">
                                <span class="font-medium text-zinc-100">{draft.id || '未命名'}</span>
                                <Show when={draft.disabled}>
                                  <span class="text-[10px] px-1.5 py-0.5 rounded bg-zinc-800/80 text-zinc-500">已禁用</span>
                                </Show>
                              </div>
                              <Show when={st()?.error}>
                                <div class="text-[11px] text-red-400 mt-0.5 line-clamp-2 max-w-[220px]">{st()?.error}</div>
                              </Show>
                            </td>
                            <td class="px-3 py-2 align-top whitespace-nowrap">
                              <span class="text-[10px] px-1.5 py-0.5 rounded bg-zinc-800 text-zinc-400">{transportLabel(draft)}</span>
                            </td>
                            <td class="px-3 py-2 align-top">
                              <span class="font-mono text-[11px] text-zinc-400 break-all line-clamp-2 max-w-[280px] block" title={endpointSummary(draft)}>
                                {endpointSummary(draft)}
                              </span>
                            </td>
                            <td class="px-3 py-2 align-top whitespace-nowrap">
                              <span class={`inline-flex items-center gap-1.5 ${badge().cls}`}>
                                <span class={`w-1.5 h-1.5 rounded-full ${badge().dot}`} />
                                {badge().text}
                              </span>
                            </td>
                            <td class="px-3 py-2 align-top text-right whitespace-nowrap">
                              <button
                                type="button"
                                class="text-zinc-300 hover:text-zinc-100 underline decoration-dotted"
                                title="查看该服务器缓存的工具名"
                                onClick={() => setToolsOpenId(toolsOpen() ? null : draft.id)}
                              >
                                {st()?.toolCount ?? 0}
                              </button>
                            </td>
                            <td class="px-3 py-2 align-top">
                              <Show when={ins().text} fallback={
                                <button
                                  type="button"
                                  class="text-zinc-600 hover:text-zinc-400"
                                  title="未抓取到 instructions，可点击编辑手动填写"
                                  onClick={() => setExpandedId(expanded() ? null : draft.id)}
                                >
                                  —
                                </button>
                              }>
                                <button
                                  type="button"
                                  class="text-left"
                                  title="点击查看/编辑"
                                  onClick={() => setExpandedId(expanded() ? null : draft.id)}
                                >
                                  <span class="text-zinc-400 line-clamp-2 break-words block max-w-[260px]">{ins().text}</span>
                                  <span class="text-[10px] text-zinc-600">
                                    {ins().manual ? '手动配置' : '服务器返回'} · {ins().text.length} 字
                                  </span>
                                </button>
                              </Show>
                            </td>
                            <td class="px-3 py-2 align-top text-center">
                              <input
                                type="checkbox"
                                checked={!draft.disabled}
                                onChange={(e) => updateDraft(row.index, { disabled: !e.currentTarget.checked })}
                                class="rounded border-zinc-600"
                              />
                            </td>
                            <td class="px-3 py-2 align-top whitespace-nowrap text-right">
                              <div class="inline-flex items-center gap-2 text-[11px]">
                                <button
                                  type="button"
                                  class="text-[color:var(--accent)] hover:underline"
                                  onClick={() => setExpandedId(expanded() ? null : draft.id)}
                                >
                                  {expanded() ? '收起' : '编辑'}
                                </button>
                                <button
                                  type="button"
                                  class="text-zinc-400 hover:text-zinc-100"
                                  onClick={() => setToolsOpenId(toolsOpen() ? null : draft.id)}
                                >
                                  列表
                                </button>
                                <button
                                  type="button"
                                  class="text-zinc-400 hover:text-zinc-100 disabled:opacity-50"
                                  disabled={refreshing() || draft.disabled}
                                  title="连接服务器重新抓取 instructions 与工具清单（需已保存）"
                                  onClick={() => handleRefreshOne(draft.id)}
                                >
                                  {refreshingId() === draft.id ? '刷新中…' : '刷新'}
                                </button>
                                <button
                                  type="button"
                                  class="text-red-400 hover:text-red-300"
                                  onClick={() => removeDraft(row.index)}
                                >
                                  删除
                                </button>
                              </div>
                            </td>
                          </tr>

                          <Show when={toolsOpen()}>
                            <tr class="bg-[color:var(--bg-elevated)]/60">
                              <td colSpan={8} class="px-4 py-3">
                                <div class="text-[11px] text-zinc-500 mb-1">
                                  {draft.id} 缓存的工具（{st()?.toolCount ?? 0} 个，工具 schema 不注入系统提示词）
                                </div>
                                <div class="font-mono text-[11px] text-zinc-400 break-all">
                                  {st()?.tools && st()!.tools!.length > 0
                                    ? st()!.tools!.join(', ')
                                    : '（暂无缓存，点击「刷新」抓取）'}
                                </div>
                              </td>
                            </tr>
                          </Show>

                          <Show when={expanded()}>
                            <tr class="bg-[color:var(--bg-elevated)]/60">
                              <td colSpan={8} class="px-4 py-3">
                                <ServerEditor
                                  draft={draft}
                                  status={st()}
                                  onChange={(patch) => updateDraft(row.index, patch)}
                                  onRemove={() => removeDraft(row.index)}
                                />
                              </td>
                            </tr>
                          </Show>
                        </>
                      );
                    }}
                  </For>
                </tbody>
              </table>
            </div>

            <Show when={drafts().length > 0}>
              <Alert tone={servers().some((s) => s.connected) ? 'success' : 'info'}>
                {servers().filter((s) => s.connected).length} 台已连接 ·
                已缓存 {servers().filter((s) => s.cached).length} / {servers().filter((s) => !s.disabled).length} 台服务器的 {toolCount()} 个工具
                —— MCP 按需连接，仅在被调用时连接并在空闲 5 分钟后自动断开
              </Alert>
            </Show>
          </div>
        </Show>

        <Show when={validateResult()}>
          {(result) => (
            <Show
              when={result().ok}
              fallback={<Alert tone="error">连接失败：{result().error || '未知错误'}</Alert>}
            >
              <Alert tone="success">测试成功 — {result().toolCount ?? 0} 个工具</Alert>
            </Show>
          )}
        </Show>

        <Show when={refreshResult()}>
          {(result) => (
            <Show
              when={result().ok}
              fallback={<Alert tone="error">更新失败：{result().error || '未知错误'}</Alert>}
            >
              <Alert tone="success">已更新缓存 — {result().toolCount ?? 0} 个工具</Alert>
            </Show>
          )}
        </Show>

        <div class="flex flex-wrap gap-2">
          <button type="button" disabled={saving() || validating() || refreshing()} onClick={handleSave} class={primaryBtnClass}>
            {saving() ? '保存中…' : '保存配置'}
          </button>
          <button type="button" disabled={saving() || validating() || refreshing()} onClick={handleValidate} class={secondaryBtnClass}>
            {validating() ? '测试中…' : '测试全部'}
          </button>
          <button type="button" disabled={saving() || validating() || refreshing()} onClick={handleRefresh} class={secondaryBtnClass}>
            {refreshing() ? '更新中…' : '更新全部'}
          </button>
        </div>

        <div class="pt-2 border-t border-[color:var(--border-subtle)] text-[11px] text-zinc-500 leading-relaxed space-y-2">
          <p><strong class="text-zinc-400 font-medium">instructions</strong>：连接服务器后抓取服务器返回的 instructions 并缓存；stdio 服务器通常不返回，可在编辑表单中手动填写，手动内容非空时覆盖服务器返回的 instructions。instructions 会注入系统提示词（每台 ≤2000 字、合计 ≤6000 字）。</p>
          <p><strong class="text-zinc-400 font-medium">工具缓存</strong>：添加或修改服务器后会自动拉取该服务器的工具清单并固定缓存，新对话不会重建；服务器端工具变化后点击「刷新」或「更新全部」重新拉取，Agent 连接时若发现变化也会自动更新缓存。</p>
          <p><strong class="text-zinc-400 font-medium">不注入工具 schema</strong>：stdio / HTTP / SSE 三种传输都不把工具名与参数 schema 注入系统提示词，模型需要时通过 mcp 网关工具按需查询（注入的提示词最少）。</p>
          <p>Agent 工具名格式：<code class="font-mono bg-zinc-800 px-1 rounded">服务器ID__工具名</code>。内置 Web 搜索请在 <strong class="text-zinc-400">设置 → 通用</strong> 启用。</p>
        </div>
      </div>
    </Show>
  );
}

function ServerEditor(props: {
  draft: MCPServerDraft;
  status?: MCPServerStatus;
  onChange: (patch: Partial<MCPServerDraft>) => void;
  onRemove: () => void;
}) {
  const effective = () => (props.status?.instructions || '').trim();
  const serverRaw = () => (props.status?.serverInstructions || '').trim();
  const manualSaves = () => !!props.draft.instructions.trim();
  const overrides = () => manualSaves() && !!serverRaw();

  return (
    <div class="space-y-4">
      <div class="grid gap-3 sm:grid-cols-2">
        <Field label="服务器 ID">
          <input
            type="text"
            value={props.draft.id}
            onInput={(e) => props.onChange({ id: e.currentTarget.value })}
            class={inputClass}
            placeholder="bing-search"
          />
        </Field>
        <Field label="启用">
          <label class="flex items-center gap-2 h-9 text-[12px] text-zinc-300">
            <input
              type="checkbox"
              checked={!props.draft.disabled}
              onChange={(e) => props.onChange({ disabled: !e.currentTarget.checked })}
              class="rounded border-zinc-600"
            />
            连接此服务器
          </label>
        </Field>
      </div>

      <Field label="连接类型">
        <div class="flex flex-wrap gap-2">
          <Chip active={props.draft.mode === 'local'} onClick={() => props.onChange({ mode: 'local' })}>本地 (stdio)</Chip>
          <Chip active={props.draft.mode === 'remote'} onClick={() => props.onChange({ mode: 'remote' })}>远程 (URL)</Chip>
        </div>
      </Field>

      <Show when={props.draft.mode === 'local'}>
        <Field label="Command">
          <input
            type="text"
            value={props.draft.command}
            onInput={(e) => props.onChange({ command: e.currentTarget.value })}
            class={inputClass}
            placeholder="npx 或 C:\\path\\to\\tool.exe"
          />
        </Field>
        <StringListEditor
          label="Args"
          items={props.draft.args}
          onChange={(args) => props.onChange({ args })}
          placeholder="参数"
        />
        <KeyValueEditor label="环境变量 (env)" pairs={props.draft.env} onChange={(env) => props.onChange({ env })} />
      </Show>

      <Show when={props.draft.mode === 'remote'}>
        <Field label="远程传输">
          <select
            value={props.draft.remoteTransport}
            onChange={(e) => props.onChange({ remoteTransport: e.currentTarget.value as MCPServerDraft['remoteTransport'] })}
            class={inputClass}
          >
            <option value="auto">自动（HTTP → SSE，兼容 Cursor）</option>
            <option value="sse">SSE</option>
            <option value="http">Streamable HTTP</option>
          </select>
        </Field>
        <Field label="URL">
          <input
            type="url"
            value={props.draft.url}
            onInput={(e) => props.onChange({ url: e.currentTarget.value })}
            class={inputClass}
            placeholder="https://example.com/mcp 或 /sse"
          />
        </Field>
        <KeyValueEditor label="请求头 (headers)" pairs={props.draft.headers} onChange={(headers) => props.onChange({ headers })} />
      </Show>

      <Field label={props.draft.mode === 'local' ? 'instructions（手动填写，stdio 服务器建议填写）' : 'instructions（手动填写，可选）'}>
        <textarea
          value={props.draft.instructions}
          onInput={(e) => props.onChange({ instructions: e.currentTarget.value })}
          rows={4}
          spellcheck={false}
          class={textareaClass}
          placeholder="手写该服务器的使用说明（会注入系统提示词）。留空则使用连接服务器后抓取的 instructions；手动内容非空时覆盖服务器返回的。"
        />
        <p class="text-[11px] text-zinc-600 mt-1">
          保存后生效；留空 = 使用服务器抓取的 instructions（stdio 服务器通常不返回，可在此手写）。
        </p>
      </Field>

      <Show when={effective()}>
        <Field label={overrides() ? '当前生效 instructions（手动覆盖，服务器返回内容被忽略）' : '已抓取的服务器 instructions（生效，注入系统提示词）'}>
          <pre class="max-h-40 overflow-auto whitespace-pre-wrap rounded-md bg-zinc-800/60 px-2.5 py-2 text-[11px] text-zinc-300 font-normal">{effective()}</pre>
        </Field>
      </Show>
      <Show when={serverRaw() && !manualSaves()}>
        <Notice text="以上为服务器 initialize 返回的 instructions（已缓存）。" />
      </Show>
      <Show when={overrides()}>
        <Notice text={`服务器返回的 instructions 已被手动内容覆盖（${serverRaw().length} 字）。清空手动内容并保存可恢复使用服务器返回的。`} />
      </Show>

      <div class="flex justify-end">
        <button type="button" onClick={props.onRemove} class="text-[12px] text-red-400 hover:text-red-300">
          删除此服务器
        </button>
      </div>
    </div>
  );
}

function Notice(props: { text: string }) {
  return <div class="text-[11px] text-zinc-500">{props.text}</div>;
}

function KeyValueEditor(props: {
  label: string;
  pairs: MCPKeyValue[];
  onChange: (pairs: MCPKeyValue[]) => void;
}) {
  const update = (index: number, patch: Partial<MCPKeyValue>) => {
    props.onChange(props.pairs.map((p, i) => (i === index ? { ...p, ...patch } : p)));
  };
  return (
    <div>
      <div class="flex items-center justify-between mb-1.5">
        <span class="text-[12px] font-medium text-zinc-300">{props.label}</span>
        <button type="button" class="text-[11px] text-[color:var(--accent)] hover:underline" onClick={() => props.onChange([...props.pairs, { key: '', value: '' }])}>
          + 添加
        </button>
      </div>
      <Show when={props.pairs.length === 0}>
        <div class="text-[11px] text-zinc-600 py-1">无</div>
      </Show>
      <div class="space-y-2">
        <For each={props.pairs}>
          {(pair, index) => (
            <div class="flex gap-2">
              <input type="text" value={pair.key} placeholder="键" onInput={(e) => update(index(), { key: e.currentTarget.value })} class={inputClass} />
              <input type="text" value={pair.value} placeholder="值" onInput={(e) => update(index(), { value: e.currentTarget.value })} class={inputClass} />
              <button type="button" onClick={() => props.onChange(props.pairs.filter((_, i) => i !== index()))} class="text-zinc-500 hover:text-red-400 px-2">×</button>
            </div>
          )}
        </For>
      </div>
    </div>
  );
}

function StringListEditor(props: {
  label: string;
  items: string[];
  placeholder?: string;
  onChange: (items: string[]) => void;
}) {
  return (
    <div>
      <div class="flex items-center justify-between mb-1.5">
        <span class="text-[12px] font-medium text-zinc-300">{props.label}</span>
        <button type="button" class="text-[11px] text-[color:var(--accent)] hover:underline" onClick={() => props.onChange([...props.items, ''])}>
          + 添加
        </button>
      </div>
      <div class="space-y-2">
        <For each={props.items}>
          {(item, index) => (
            <div class="flex gap-2">
              <input
                type="text"
                value={item}
                placeholder={props.placeholder}
                onInput={(e) => {
                  const next = [...props.items];
                  next[index()] = e.currentTarget.value;
                  props.onChange(next);
                }}
                class={inputClass}
              />
              <button type="button" onClick={() => props.onChange(props.items.filter((_, i) => i !== index()))} class="text-zinc-500 hover:text-red-400 px-2">×</button>
            </div>
          )}
        </For>
      </div>
    </div>
  );
}

function uniqueId(drafts: MCPServerDraft[], base: string): string {
  let id = base;
  let n = 1;
  const existing = new Set(drafts.map((d) => d.id));
  while (existing.has(id)) {
    id = `${base}-${n++}`;
  }
  return id;
}

function ModeTab(props: { active: boolean; onClick: () => void; children: any }) {
  return (
    <button
      type="button"
      onClick={props.onClick}
      class={`h-8 px-3 rounded-md text-[12px] font-medium transition ${
        props.active
          ? 'bg-[color:var(--accent)] text-[color:var(--on-primary)]'
          : 'border border-[color:var(--border-default)] text-zinc-400 hover:text-zinc-200'
      }`}
    >
      {props.children}
    </button>
  );
}

function Chip(props: { active: boolean; onClick: () => void; children: any }) {
  return (
    <button
      type="button"
      onClick={props.onClick}
      class={`h-8 px-3 rounded-md text-[12px] border transition ${
        props.active
          ? 'border-[color:var(--accent)] bg-[color:var(--accent)]/10 text-zinc-100'
          : 'border-[color:var(--border-default)] text-zinc-500 hover:text-zinc-300'
      }`}
    >
      {props.children}
    </button>
  );
}

function Field(props: { label: string; children: any }) {
  return (
    <div>
      <label class="text-[12px] font-medium text-zinc-300 mb-1.5 block">{props.label}</label>
      {props.children}
    </div>
  );
}

function Alert(props: { tone: 'error' | 'success' | 'info'; children: any }) {
  const cls = props.tone === 'error'
    ? 'text-red-400 bg-red-400/10'
    : props.tone === 'info'
      ? 'text-zinc-300 bg-zinc-500/10'
      : 'text-emerald-400 bg-emerald-400/10';
  return <div class={`text-[11.5px] rounded-md px-3 py-2 whitespace-pre-wrap ${cls}`}>{props.children}</div>;
}

function LoadingState() {
  return (
    <div class="py-4 flex items-center gap-2 text-[12px] text-zinc-500">
      <svg class="w-3.5 h-3.5 animate-spin" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2.5">
        <path stroke-linecap="round" stroke-linejoin="round" d="M12 4v4m0 8v4m8-8h-4M8 12H4" />
      </svg>
      加载中…
    </div>
  );
}

function Card(props: { title: string; description?: string; children: any }) {
  return (
    <section class="rounded-xl border border-[color:var(--border-subtle)] bg-[color:var(--bg-surface)] overflow-hidden">
      <div class="px-5 py-4 border-b border-[color:var(--border-subtle)]">
        <h2 class="text-[14px] font-semibold text-zinc-100">{props.title}</h2>
        <Show when={props.description}>
          <p class="text-[12px] text-zinc-500 mt-1">{props.description}</p>
        </Show>
      </div>
      <div class="px-5 py-4">{props.children}</div>
    </section>
  );
}

function Row(props: { label: string; children: any }) {
  return (
    <div class="flex items-start justify-between gap-4 py-2">
      <span class="text-[12px] text-zinc-500 shrink-0 w-24">{props.label}</span>
      <div class="flex-1 min-w-0">{props.children}</div>
    </div>
  );
}

const inputClass =
  'w-full h-9 px-3 rounded-md border border-[color:var(--border-default)] bg-[color:var(--bg-surface)] text-[12px] text-zinc-100 focus:outline-none focus:border-[color:var(--accent)]';

const textareaClass =
  'w-full px-3 py-2.5 rounded-md border border-[color:var(--border-default)] bg-[color:var(--bg-elevated)] text-[12px] font-mono text-zinc-100 leading-relaxed focus:outline-none focus:border-[color:var(--accent)] resize-y';

const primaryBtnClass =
  'h-8 px-3.5 rounded-md text-[12px] font-medium bg-[color:var(--accent)] text-[color:var(--on-primary)] hover:bg-[color:var(--accent-hover)] disabled:opacity-50 transition';

const secondaryBtnClass =
  'h-8 px-3.5 rounded-md text-[12px] font-medium border border-[color:var(--border-default)] text-zinc-300 hover:text-zinc-100 hover:bg-[color:var(--bg-hover)] disabled:opacity-50 transition';
