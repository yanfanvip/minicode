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
  localExampleDraft,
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

        <Card title="MCP 配置" description="添加本地子进程或远程 URL 服务器；连接按需建立，未使用时不保持连接（空闲 5 分钟自动断开）。">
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
  const [raw, setRaw] = createSignal('');
  const [globalPath, setGlobalPath] = createSignal('');
  const [servers, setServers] = createSignal<MCPServerStatus[]>([]);
  const [connected, setConnected] = createSignal(false);
  const [toolCount, setToolCount] = createSignal(0);
  const [loading, setLoading] = createSignal(true);
  const [saving, setSaving] = createSignal(false);
  const [validating, setValidating] = createSignal(false);
  const [refreshing, setRefreshing] = createSignal(false);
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
  };

  const statusFor = (id: string) => servers().find((s) => s.id === id);

  return (
    <Show when={!loading()} fallback={<LoadingState />}>
      <Show when={error()}>
        <Alert tone="error">{error()}</Alert>
      </Show>

      <div class="space-y-4">
        <Show when={globalPath()}>
          <div class="text-[11px] text-zinc-500">
            配置文件：<code class="font-mono text-zinc-400 break-all">{globalPath()}</code>
          </div>
        </Show>

        <Show when={servers().length > 0}>
          <Alert tone={servers().some((s) => s.connected) ? 'success' : 'info'}>
            {servers().filter((s) => s.connected).length} 台已连接 ·
            已缓存 {servers().filter((s) => s.cached).length} / {servers().filter((s) => !s.disabled).length} 台服务器的 {toolCount()} 个工具
            —— MCP 按需连接，仅在被调用时连接并在空闲 5 分钟后自动断开
          </Alert>
        </Show>

        <Show when={saveError()}>
          <Alert tone="error">{saveError()}</Alert>
        </Show>

        <div class="flex flex-wrap items-center gap-2">
          <ModeTab active={viewMode() === 'visual'} onClick={() => (viewMode() === 'json' ? switchToVisual() : setViewMode('visual'))}>
            可视化
          </ModeTab>
          <ModeTab active={viewMode() === 'json'} onClick={() => (viewMode() === 'visual' ? switchToJson() : setViewMode('json'))}>
            高级 JSON
          </ModeTab>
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
            <div class="flex flex-wrap gap-2">
              <button type="button" onClick={() => addDraft(localExampleDraft())} class={secondaryBtnClass}>
                + 本地服务器
              </button>
              <button type="button" onClick={() => addDraft(remoteExampleDraft())} class={secondaryBtnClass}>
                + 远程服务器
              </button>
              <button type="button" onClick={() => addDraft(emptyServerDraft('my-mcp'))} class={ghostBtnClass}>
                空白条目
              </button>
            </div>

            <Show when={drafts().length === 0}>
              <div class="text-[12px] text-zinc-500 py-6 text-center border border-dashed border-[color:var(--border-subtle)] rounded-lg">
                尚未配置 MCP 服务器。点击上方按钮添加本地或远程服务器。
              </div>
            </Show>

            <For each={drafts()}>
              {(draft, index) => (
                <ServerCard
                  draft={draft}
                  status={statusFor(draft.id)}
                  expanded={expandedId() === draft.id}
                  onToggle={() => setExpandedId(expandedId() === draft.id ? null : draft.id)}
                  onChange={(patch) => updateDraft(index(), patch)}
                  onRemove={() => removeDraft(index())}
                />
              )}
            </For>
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
            {refreshing() ? '更新中…' : '更新'}
          </button>
        </div>

        <div class="pt-2 border-t border-[color:var(--border-subtle)] text-[11px] text-zinc-500 leading-relaxed space-y-2">
          <p><strong class="text-zinc-400 font-medium">工具缓存</strong>：添加或修改服务器后会自动拉取该服务器的工具清单并固定缓存，新对话不会重建；服务器端工具变化后点击「更新」重新拉取已保存配置并保存，Agent 连接时若发现变化也会自动更新缓存。</p>
          <p><strong class="text-zinc-400 font-medium">本地模式</strong>：启动子进程（command + args），与 Cursor stdio 配置相同。Windows 推荐使用 <code class="font-mono bg-zinc-800 px-1 rounded">cmd /c npx -y package</code>。</p>
          <p><strong class="text-zinc-400 font-medium">远程模式</strong>：通过 URL 连接 SSE 或 Streamable HTTP 端点；「自动」会先尝试 HTTP 再回退 SSE（与 Cursor 行为一致）。</p>
          <p>Agent 工具名格式：<code class="font-mono bg-zinc-800 px-1 rounded">服务器ID__工具名</code>。内置 Web 搜索请在 <strong class="text-zinc-400">设置 → 通用</strong> 启用。</p>
        </div>
      </div>
    </Show>
  );
}

function ServerCard(props: {
  draft: MCPServerDraft;
  status?: MCPServerStatus;
  expanded: boolean;
  onToggle: () => void;
  onChange: (patch: Partial<MCPServerDraft>) => void;
  onRemove: () => void;
}) {
  const connected = () => props.status?.connected;
  const statusError = () => props.status?.error;
  const cached = () => props.status?.cached;
  const toolCount = () => props.status?.toolCount ?? 0;
  const instructions = () => props.status?.instructions?.trim() || '';
  // 按需连接语义：绿=持有活跃连接；蓝=仅有缓存（未使用中）；红=从未成功连接。
  const dotClass = () => {
    if (props.draft.disabled) return 'bg-zinc-600';
    if (connected()) return 'bg-emerald-400';
    if (cached()) return 'bg-sky-400';
    return 'bg-red-400';
  };

  return (
    <div class="rounded-lg border border-[color:var(--border-subtle)] bg-[color:var(--bg-elevated)] overflow-hidden">
      <button
        type="button"
        class="w-full flex items-start gap-3 px-4 py-3 text-left hover:bg-[color:var(--bg-hover)] transition"
        onClick={props.onToggle}
      >
        <span class={`mt-1.5 w-2 h-2 rounded-full shrink-0 ${dotClass()}`} />
        <div class="min-w-0 flex-1">
          <div class="flex flex-wrap items-center gap-2">
            <span class="font-medium text-zinc-100 text-[13px]">{props.draft.id || '未命名'}</span>
            <span class="text-[10px] px-1.5 py-0.5 rounded bg-zinc-800 text-zinc-400">{transportLabel(props.draft)}</span>
            <Show when={props.draft.disabled}>
              <span class="text-[10px] px-1.5 py-0.5 rounded bg-zinc-800/80 text-zinc-500">已禁用</span>
            </Show>
          </div>
          <div class="font-mono text-[11px] text-zinc-500 truncate mt-0.5">{endpointSummary(props.draft)}</div>
          <Show when={cached() || connected()}>
            <div class="text-[11px] text-zinc-400 mt-0.5">
              缓存 {toolCount()} 个工具 · {connected() ? '当前已连接（有空闲时使用，5 分钟无活动自动断开）' : '未连接，按需连接'}
            </div>
          </Show>
          <Show when={statusError()}>
            <div class="text-[11px] text-red-400 mt-1 line-clamp-2">{statusError()}</div>
          </Show>
        </div>
        <span class="text-zinc-500 text-[12px] shrink-0">{props.expanded ? '▲' : '▼'}</span>
      </button>

      <Show when={props.expanded}>
        <div class="px-4 pb-4 pt-1 space-y-4 border-t border-[color:var(--border-subtle)]">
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

          <Show when={instructions()}>
            <Field label="服务器 instructions（已写入系统提示词）">
              <pre class="max-h-40 overflow-auto whitespace-pre-wrap rounded-md bg-zinc-800/60 px-2.5 py-2 text-[11px] text-zinc-300 font-normal">{instructions()}</pre>
            </Field>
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

          <div class="flex justify-end">
            <button type="button" onClick={props.onRemove} class="text-[12px] text-red-400 hover:text-red-300">
              删除此服务器
            </button>
          </div>
        </div>
      </Show>
    </div>
  );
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

const ghostBtnClass =
  'h-8 px-3.5 rounded-md text-[12px] font-medium text-zinc-500 hover:text-zinc-300 hover:bg-[color:var(--bg-hover)] transition';
