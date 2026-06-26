import { Show, For, createSignal, onMount } from 'solid-js';
import { useServer } from '../../context/server';
import {
  getMCPConfig,
  setMCPConfig,
  validateMCPConfig,
  type MCPConfig,
  type MCPServerStatus,
} from '../../api/client';

export default function MCPSettings() {
  const server = useServer();

  return (
    <div class="page-shell">
      <header class="mb-10">
        <h1 class="text-2xl font-semibold tracking-tight text-zinc-50">MCP 工具</h1>
        <p class="text-[13px] text-zinc-500 mt-1.5">
          通过 <code class="font-mono bg-zinc-800 px-1 rounded">mcp.json</code> 配置 MCP 服务器（与 Cursor 格式兼容），扩展 Agent 工具集。
        </p>
      </header>

      <div class="space-y-6">
        <Card title="工作区" description="项目级配置保存在 .minicode/mcp.json；用户级配置可放在 ~/.minicode/mcp.json。">
          <Row label="目录">
            <span class="font-mono text-[12px] text-zinc-200 break-all text-right">
              {server.directory() || '—'}
            </span>
          </Row>
        </Card>

        <Card
          title="MCP 配置"
          description="JSON 格式与 Cursor 一致。command 可使用完整路径（Windows 推荐），或通过 npx 运行 npm 包。"
        >
          <MCPConfigEditor />
        </Card>
      </div>
    </div>
  );
}

function MCPConfigEditor() {
  const [raw, setRaw] = createSignal('');
  const [configPath, setConfigPath] = createSignal('');
  const [globalPath, setGlobalPath] = createSignal('');
  const [servers, setServers] = createSignal<MCPServerStatus[]>([]);
  const [connected, setConnected] = createSignal(false);
  const [toolCount, setToolCount] = createSignal(0);
  const [loading, setLoading] = createSignal(true);
  const [saving, setSaving] = createSignal(false);
  const [validating, setValidating] = createSignal(false);
  const [error, setError] = createSignal('');
  const [saveError, setSaveError] = createSignal('');
  const [validateResult, setValidateResult] = createSignal<{ ok: boolean; toolCount?: number; tools?: string[]; error?: string } | null>(null);

  const applyResponse = (cfg: MCPConfig) => {
    if (cfg.raw != null) setRaw(cfg.raw);
    if (cfg.configPath) setConfigPath(cfg.configPath);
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

  const handleSave = async () => {
    setSaving(true);
    setSaveError('');
    setValidateResult(null);
    try {
      applyResponse(await setMCPConfig({ raw: raw() }));
    } catch (e: any) {
      setSaveError(e.message || '保存失败');
    } finally {
      setSaving(false);
    }
  };

  const handleValidate = async () => {
    setValidating(true);
    setValidateResult(null);
    try {
      const result = await validateMCPConfig({ raw: raw() });
      setValidateResult(result);
      if (result.servers) setServers(result.servers);
    } catch (e: any) {
      setValidateResult({ ok: false, error: e.message || '测试失败' });
    } finally {
      setValidating(false);
    }
  };

  const insertExample = () => {
    setRaw(`{
  "mcpServers": {
    "bing-search": {
      "command": "npx",
      "args": ["-y", "bing-cn-mcp"]
    },
    "filesystem": {
      "command": "npx",
      "args": ["-y", "@modelcontextprotocol/server-filesystem", "YOUR_PROJECT_PATH"],
      "disabled": true
    },
    "ogden": {
      "command": "C:\\\\path\\\\to\\\\ogden.exe",
      "args": ["mcp"],
      "disabled": true
    }
  }
}
`);
  };

  return (
    <Show when={!loading()} fallback={
      <div class="py-4 flex items-center gap-2 text-[12px] text-zinc-500">
        <svg class="w-3.5 h-3.5 animate-spin" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2.5">
          <path stroke-linecap="round" stroke-linejoin="round" d="M12 4v4m0 8v4m8-8h-4M8 12H4" />
        </svg>
        加载中…
      </div>
    }>
      <Show when={error()}>
        <div class="text-[12px] text-red-400 bg-red-400/10 rounded-md px-3 py-2 mb-3">{error()}</div>
      </Show>

      <div class="space-y-4">
        <Show when={configPath()}>
          <div class="text-[11px] text-zinc-500 space-y-1">
            <div>项目配置：<code class="font-mono text-zinc-400 break-all">{configPath()}</code></div>
            <Show when={globalPath()}>
              <div>全局配置：<code class="font-mono text-zinc-400 break-all">{globalPath()}</code></div>
            </Show>
          </div>
        </Show>

        <Show when={connected() || servers().some((s) => s.connected)}>
          <div class="flex items-center gap-2 text-[11.5px] text-emerald-400 bg-emerald-400/10 rounded-md px-3 py-2">
            <span class="w-1.5 h-1.5 rounded-full bg-emerald-400 shrink-0" />
            已连接 {servers().filter((s) => s.connected).length} / {servers().filter((s) => !s.disabled).length} 台服务器 — 共 {toolCount()} 个工具
          </div>
        </Show>

        <Show when={saveError()}>
          <div class="text-[11.5px] text-red-400 bg-red-400/10 rounded-md px-3 py-2 whitespace-pre-wrap">{saveError()}</div>
        </Show>

        <Show when={servers().length > 0}>
          <div class="space-y-2">
            <div class="text-[12px] font-medium text-zinc-300">服务器状态</div>
            <For each={servers()}>
              {(s) => (
                <div class="flex items-start gap-2 text-[11.5px] px-3 py-2 rounded-md bg-[color:var(--bg-elevated)] border border-[color:var(--border-subtle)]">
                  <span class={`mt-1 w-1.5 h-1.5 rounded-full shrink-0 ${s.connected ? 'bg-emerald-400' : s.disabled ? 'bg-zinc-600' : 'bg-red-400'}`} />
                  <div class="min-w-0 flex-1">
                    <div class="font-medium text-zinc-200">{s.id}</div>
                    <div class="font-mono text-zinc-500 truncate">{s.command} {Array.isArray(s.args) ? s.args.join(' ') : ''}</div>
                    <Show when={s.error}>
                      <div class="text-red-400 mt-1 whitespace-pre-wrap">{s.error}</div>
                    </Show>
                  </div>
                </div>
              )}
            </For>
          </div>
        </Show>

        <div>
          <div class="flex items-center justify-between mb-1.5">
            <label class="text-[12px] font-medium text-zinc-300">mcp.json</label>
            <button type="button" onClick={insertExample} class="text-[11px] text-[color:var(--accent)] hover:underline">
              插入示例
            </button>
          </div>
          <textarea
            value={raw()}
            onInput={(e) => setRaw(e.currentTarget.value)}
            rows={18}
            spellcheck={false}
            class="w-full px-3 py-2.5 rounded-md border border-[color:var(--border-default)] bg-[color:var(--bg-elevated)]
                   text-[12px] font-mono text-zinc-100 leading-relaxed focus:outline-none focus:border-[color:var(--accent)] transition resize-y"
          />
        </div>

        <Show when={validateResult()}>
          {(result) => (
            <Show
              when={result().ok}
              fallback={
                <div class="text-[11.5px] text-red-400 bg-red-400/10 rounded-md px-3 py-2 whitespace-pre-wrap">
                  连接失败：{result().error || '未知错误'}
                </div>
              }
            >
              <div class="text-[11.5px] text-emerald-400 bg-emerald-400/10 rounded-md px-3 py-2">
                测试成功 — {result().toolCount ?? 0} 个工具
              </div>
            </Show>
          )}
        </Show>

        <div class="flex flex-wrap gap-2">
          <button type="button" disabled={saving() || validating()} onClick={handleSave} class={primaryBtnClass}>
            {saving() ? '保存中…' : '保存并重连'}
          </button>
          <button type="button" disabled={saving() || validating()} onClick={handleValidate} class={secondaryBtnClass}>
            {validating() ? '测试中…' : '测试全部'}
          </button>
        </div>

        <div class="pt-2 border-t border-[color:var(--border-subtle)] text-[11px] text-zinc-500 leading-relaxed space-y-2">
          <p>可同时配置多台 MCP 服务器；项目级与全局配置会合并，同名服务器以项目配置为准。</p>
          <p>格式与 Cursor 相同：<code class="font-mono bg-zinc-800 px-1 rounded">mcpServers</code> 下每个 key 为一台服务器。</p>
          <p>Windows 上若命令不在 PATH 中，请写完整路径，例如 <code class="font-mono bg-zinc-800 px-1 rounded">C:\\tools\\ogden.exe</code>，或使用 <code class="font-mono bg-zinc-800 px-1 rounded">npx -y @package/name</code>。</p>
          <p>Agent 中工具名格式为 <code class="font-mono bg-zinc-800 px-1 rounded">服务器ID__工具名</code>（如 <code class="font-mono bg-zinc-800 px-1 rounded">bing-search__bing_search</code>）。内置 Web 搜索请在 <strong class="text-zinc-400">设置 → 通用</strong> 中启用，与项目 MCP 配置独立。</p>
        </div>
      </div>
    </Show>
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

const primaryBtnClass =
  'h-8 px-3.5 rounded-md text-[12px] font-medium bg-[color:var(--accent)] text-[color:var(--on-primary)] hover:bg-[color:var(--accent-hover)] disabled:opacity-50 transition';

const secondaryBtnClass =
  'h-8 px-3.5 rounded-md text-[12px] font-medium border border-[color:var(--border-default)] text-zinc-300 hover:text-zinc-100 hover:bg-[color:var(--bg-hover)] disabled:opacity-50 transition';
