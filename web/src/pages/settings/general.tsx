import { Show, For, createMemo, createSignal, onMount } from 'solid-js';
import { useNavigate } from '@solidjs/router';
import { useServer } from '../../context/server';
import { useSession } from '../../context/session';
import { useTheme } from '../../context/theme';
import { getCallGraphAgentConfig, setCallGraphAgentConfig, getSearchConfig, setSearchConfig, getMemoryConfig, setMemoryConfig, getProviderConfigs, type MemoryConfig } from '../../api/client';
import { EMBED_PROVIDERS, providerDefsFromConfigs } from '../../lib/providers';
import { enabledSelectableModels, PROVIDER_LABELS } from '../../lib/models';

export default function GeneralSettings() {
  const server = useServer();
  const session = useSession();
  const theme = useTheme();
  const navigate = useNavigate();

  const stats = createMemo(() => {
    const all = session.models();
    const enabled = all.filter((m) => m.enabled);
    const providers = new Set(all.map((m) => m.providerId));
    const customs = all.filter((m) => m.isCustom);
    return {
      total: all.length,
      enabled: enabled.length,
      providers: providers.size,
      customs: customs.length,
    };
  });

  const defaultModelOptions = createMemo(() => {
    const enabled = enabledSelectableModels(session.models());
    const currentId = session.selectedModel();
    if (currentId && !enabled.some((m) => m.id === currentId)) {
      const current = session.models().find((m) => m.id === currentId);
      if (current) return [current, ...enabled];
    }
    return enabled;
  });

  const currentDefaultModel = createMemo(() => {
    const id = session.selectedModel();
    return defaultModelOptions().find((m) => m.id === id) || defaultModelOptions()[0];
  });

  const handleDefaultModelChange = async (modelId: string) => {
    if (!modelId || modelId === session.selectedModel()) return;
    const model = session.models().find((m) => m.id === modelId);
    if (model && !model.enabled) {
      await session.toggleModel(model, true);
    }
    await session.selectModel(modelId);
  };

  return (
    <div class="max-w-3xl mx-auto px-8 py-10">
      {/* Page header */}
      <header class="mb-10">
        <h1 class="text-2xl font-semibold tracking-tight text-zinc-50">通用</h1>
        <p class="text-[13px] text-zinc-500 mt-1.5">
          工作区信息及本会话的高级默认设置。
        </p>
      </header>

      <div class="space-y-6">
        {/* Workspace card */}
        <Card title="工作区" description="MiniCode 当前操作的项目目录。">
          <Row label="目录">
            <span class="font-mono text-[12px] text-zinc-200 break-all">
              {server.directory() || '—'}
            </span>
          </Row>
          <Row label="连接">
            <div class="flex items-center gap-2">
              <span class={`w-1.5 h-1.5 rounded-full ${server.connected() ? 'bg-emerald-400' : 'bg-zinc-600'}`} />
              <span class="text-[12px] text-zinc-200">
                {server.connected() ? '已连接' : '已断开'}
              </span>
            </div>
          </Row>
          <Show when={server.branch()}>
            <Row label="分支">
              <span class="font-mono text-[12px] text-zinc-200">{server.branch()}</span>
            </Row>
          </Show>
        </Card>

        {/* Agentic memory */}
        <Card
          title="Agent 记忆"
          description="启用后，会话上下文由知识图谱压缩而非重放完整历史。Embedding 用于语义召回；合成仍使用当前聊天模型。"
        >
          <MemoryConfigForm />
        </Card>

        {/* Call graph card */}
        <Card
          title="调用图 Agent 指令"
          description="启用后，构建与计划 Agent 会主动将遇到的每个符号与关系映射到持久化代码知识图谱中。"
        >
          <CallGraphConfigForm />
        </Card>

        {/* Search card */}
        <Card
          title="Web 搜索 Agent"
          description="通过无头 Chrome 启用并行 Web 研究。构建与笔记 Agent 可调用 deep_search 获取并综合实时信息。需要重启服务器后生效。"
        >
          <SearchConfigForm />
        </Card>

        {/* Theme card */}
        <Card
          title="主题"
          description="为当前项目设置主强调色。完整调色板将自动推导并按目录持久保存。"
        >
          <ThemePicker />
        </Card>

        {/* Models summary */}
        <Card
          title="模型"
          description="管理各会话中可用的 AI 模型。"
          action={
            <button
              type="button"
              onClick={() => navigate('/settings/models')}
              class="h-8 px-3 text-[12px] font-medium text-zinc-200 border border-[color:var(--border-default)]
                     hover:border-[color:var(--border-strong)] hover:bg-[color:var(--bg-hover)]
                     rounded-lg transition flex items-center gap-1.5"
            >
              管理
              <svg class="w-3 h-3" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2">
                <path stroke-linecap="round" stroke-linejoin="round" d="M9 5l7 7-7 7" />
              </svg>
            </button>
          }
        >
          <div class="grid grid-cols-4 gap-px rounded-lg overflow-hidden bg-[color:var(--border-subtle)]">
            <Stat label="已启用" value={stats().enabled} />
            <Stat label="可用" value={stats().total} />
            <Stat label="提供商" value={stats().providers} />
            <Stat label="自定义" value={stats().customs} />
          </div>
          <Show when={defaultModelOptions().length > 0}>
            <div class="pt-3 mt-3 border-t border-[color:var(--border-subtle)]">
              <label class="block text-[11px] text-zinc-500 mb-1.5">默认模型</label>
              <select
                value={currentDefaultModel()?.id || session.selectedModel() || ''}
                onChange={(e) => handleDefaultModelChange(e.currentTarget.value)}
                class="w-full h-9 px-3 rounded-lg bg-[color:var(--bg-elevated)] border border-[color:var(--border-default)]
                       text-[12.5px] text-zinc-100 focus:outline-none focus:border-[color:var(--border-strong)] transition"
              >
                <For each={defaultModelOptions()}>
                  {(m) => (
                    <option value={m.id}>
                      {m.name} ({PROVIDER_LABELS[m.providerId] || m.providerId}){m.enabled ? '' : ' — 未启用'}
                    </option>
                  )}
                </For>
              </select>
              <p class="text-[11px] text-zinc-500 mt-1.5">
                用于首页与新会话的默认模型，可在聊天框中随时切换。
              </p>
            </div>
          </Show>
          <Show when={defaultModelOptions().length === 0}>
            <div class="pt-3 mt-3 border-t border-[color:var(--border-subtle)]">
              <p class="text-[12px] text-zinc-500">
                暂无可用模型。请先在
                {' '}
                <button
                  type="button"
                  onClick={() => navigate('/settings/models')}
                  class="text-[color:var(--accent)] hover:underline"
                >
                  模型设置
                </button>
                {' '}
                中配置提供商并启用模型。
              </p>
            </div>
          </Show>
        </Card>

        {/* Keyboard shortcuts */}
        <Card title="键盘快捷键" description="应用内可用的快捷键。">
          <div class="space-y-2">
            <Shortcut keys={['Enter']} description="发送消息" />
            <Shortcut keys={['Shift', 'Enter']} description="插入换行" />
            <Shortcut keys={['⌘', 'N']} description="开始新会话" />
          </div>
        </Card>
      </div>
    </div>
  );
}

function Card(props: { title: string; description?: string; action?: any; children: any }) {
  return (
    <section class="rounded-xl border border-[color:var(--border-subtle)] bg-[color:var(--bg-surface)] overflow-hidden">
      <header class="px-5 pt-4 pb-3 flex items-start justify-between gap-4 border-b border-[color:var(--border-subtle)]">
        <div class="min-w-0">
          <h2 class="text-[14px] font-semibold text-zinc-100">{props.title}</h2>
          <Show when={props.description}>
            <p class="text-[12px] text-zinc-500 mt-0.5">{props.description}</p>
          </Show>
        </div>
        {props.action}
      </header>
      <div class="px-5 py-4">{props.children}</div>
    </section>
  );
}

function Row(props: { label: string; children: any }) {
  return (
    <div class="flex items-start justify-between gap-4 py-2 first:pt-0 last:pb-0">
      <div class="text-[12px] text-zinc-500 shrink-0 pt-0.5 w-24">{props.label}</div>
      <div class="flex-1 min-w-0 text-right">{props.children}</div>
    </div>
  );
}

function Stat(props: { label: string; value: number | string }) {
  return (
    <div class="bg-[color:var(--bg-surface)] px-3 py-3 text-center">
      <div class="text-[18px] font-semibold text-zinc-100 tabular-nums leading-none">{props.value}</div>
      <div class="text-[10.5px] text-zinc-500 mt-1.5 uppercase tracking-wider">{props.label}</div>
    </div>
  );
}

function Shortcut(props: { keys: string[]; description: string }) {
  return (
    <div class="flex items-center justify-between py-1">
      <span class="text-[12.5px] text-zinc-300">{props.description}</span>
      <div class="flex items-center gap-1">
        <For each={props.keys}>
          {(k, i) => (
            <span class="flex items-center gap-1">
              <Show when={i() > 0}>
                <span class="text-zinc-600 text-[10px]">+</span>
              </Show>
              <kbd class="px-1.5 py-0.5 rounded border border-[color:var(--border-default)] bg-[color:var(--bg-elevated)] font-mono text-[10.5px] text-zinc-300">
                {k}
              </kbd>
            </span>
          )}
        </For>
      </div>
    </div>
  );
}

const DEFAULT_EMBED_MODEL_HINTS: Record<string, string> = {
  local: 'bge-small-zh-v1.5',
  openai: 'text-embedding-3-small',
  openrouter: 'openai/text-embedding-3-small',
  ollama: 'nomic-embed-text',
  openai_compat: 'text-embedding-3-small',
};

function MemoryConfigForm() {
  const [enabled, setEnabled] = createSignal(false);
  const [providerId, setProviderId] = createSignal('local');
  const [embedModel, setEmbedModel] = createSignal('');
  const [embedProviders, setEmbedProviders] = createSignal(EMBED_PROVIDERS);
  const [loading, setLoading] = createSignal(true);
  const [saving, setSaving] = createSignal(false);
  const [error, setError] = createSignal('');

  onMount(async () => {
    try {
      const [cfg, providerCfgs] = await Promise.all([
        getMemoryConfig(),
        getProviderConfigs(),
      ]);
      setEnabled(cfg.enabled);
      setProviderId(cfg.embedProviderId || 'local');
      setEmbedModel(cfg.embedModel || '');
      const customEmbed = providerDefsFromConfigs(
        providerCfgs.filter((c) => c.isCustom || c.openaiCompat)
      ).filter((p) => p.supportsEmbed && !EMBED_PROVIDERS.some((e) => e.id === p.id));
      setEmbedProviders([...EMBED_PROVIDERS, ...customEmbed]);
    } catch {
      // keep defaults
    } finally {
      setLoading(false);
    }
  });

  const modelHint = createMemo(() => {
    const id = providerId();
    return DEFAULT_EMBED_MODEL_HINTS[id] || (id === 'local' ? 'bge-small-zh-v1.5' : 'embedding 模型 ID');
  });

  const usesRemoteProvider = () => providerId() !== 'local';

  const save = async (patch: Partial<MemoryConfig>) => {
    setSaving(true);
    setError('');
    try {
      const cfg = await setMemoryConfig({
        enabled: patch.enabled ?? enabled(),
        embedProviderId: patch.embedProviderId ?? providerId(),
        embedModel: patch.embedModel ?? embedModel(),
        embedBaseUrl: patch.embedBaseUrl ?? '',
      });
      setEnabled(cfg.enabled);
      setProviderId(cfg.embedProviderId || 'local');
      setEmbedModel(cfg.embedModel || '');
    } catch (e: any) {
      setError(e?.message || '保存失败');
      throw e;
    } finally {
      setSaving(false);
    }
  };

  const handleToggle = async () => {
    const next = !enabled();
    setEnabled(next);
    try {
      await save({ enabled: next });
    } catch {
      setEnabled(!next);
    }
  };

  const handleProviderChange = async (id: string) => {
    const prev = providerId();
    const hint = DEFAULT_EMBED_MODEL_HINTS[id];
    const nextModel = hint && hint !== 'bge-small-zh-v1.5' ? hint : embedModel();
    setProviderId(id);
    if (hint && (id !== prev || !embedModel())) {
      setEmbedModel(hint === 'bge-small-zh-v1.5' ? '' : hint);
    }
    if (enabled()) {
      try {
        await save({ embedProviderId: id, embedModel: nextModel });
      } catch {
        setProviderId(prev);
      }
    }
  };

  const handleModelBlur = async () => {
    if (!enabled()) return;
    try {
      await save({});
    } catch {
      // error shown via setError
    }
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
      <div class="space-y-4">
        <div class="flex items-center justify-between gap-4">
          <div class="min-w-0">
            <div class="text-[13px] text-zinc-100 font-medium">启用 Agent 记忆</div>
            <div class="text-[11.5px] text-zinc-500 mt-0.5 leading-snug">
              长会话中按语义召回历史事实，减少 token 消耗。对新会话立即生效。
            </div>
          </div>
          <button
            type="button"
            role="switch"
            aria-checked={enabled()}
            disabled={saving()}
            onClick={handleToggle}
            class={`relative inline-flex h-5 w-9 shrink-0 cursor-pointer rounded-full border-2 border-transparent
              transition-colors duration-200 focus:outline-none disabled:opacity-50
              ${enabled() ? 'bg-[color:var(--accent)]' : 'bg-zinc-700'}`}
          >
            <span class={`pointer-events-none inline-block h-4 w-4 transform rounded-full bg-white shadow
              transition duration-200 ${enabled() ? 'translate-x-4' : 'translate-x-0'}`} />
          </button>
        </div>

        <Show when={enabled()}>
          <div class="pt-3 border-t border-[color:var(--border-subtle)] space-y-3">
            <div>
              <label class="block text-[11px] text-zinc-500 mb-1.5">Embedding 提供商</label>
              <select
                value={providerId()}
                disabled={saving()}
                onChange={(e) => handleProviderChange(e.currentTarget.value)}
                class="w-full h-9 px-3 rounded-lg bg-[color:var(--bg-elevated)] border border-[color:var(--border-default)]
                       text-[12.5px] text-zinc-100 focus:outline-none focus:border-[color:var(--border-strong)]"
              >
                <For each={embedProviders()}>
                  {(p) => <option value={p.id}>{p.label}</option>}
                </For>
              </select>
              <Show when={usesRemoteProvider()}>
                <p class="text-[11px] text-zinc-500 mt-1.5">
                  API Key 与 Base URL 请在
                  {' '}
                  <a href="/settings/models" class="text-[color:var(--accent)] hover:underline">模型设置</a>
                  {' '}
                  中配置对应提供商；也可在此单独填写 Base URL 覆盖。
                </p>
              </Show>
              <Show when={!usesRemoteProvider()}>
                <p class="text-[11px] text-zinc-500 mt-1.5">
                  内置模型（bge-small-zh-v1.5）首次使用时从 hf-mirror.com 下载约 90MB ONNX 权重，不会在启动时预下载。
                </p>
              </Show>
            </div>

            <Show when={usesRemoteProvider()}>
              <div>
                <label class="block text-[11px] text-zinc-500 mb-1.5">Embedding 模型</label>
                <input
                  type="text"
                  value={embedModel()}
                  disabled={saving()}
                  placeholder={modelHint()}
                  onInput={(e) => setEmbedModel(e.currentTarget.value)}
                  onBlur={handleModelBlur}
                  class="w-full h-9 px-3 rounded-lg bg-[color:var(--bg-elevated)] border border-[color:var(--border-default)]
                         text-[12.5px] text-zinc-100 font-mono placeholder-zinc-600
                         focus:outline-none focus:border-[color:var(--border-strong)]"
                />
              </div>
            </Show>
          </div>
        </Show>

        <Show when={error()}>
          <p class="text-[11.5px] text-red-400">{error()}</p>
        </Show>
      </div>
    </Show>
  );
}

function CallGraphConfigForm() {
  const [enabled, setEnabled] = createSignal(true);
  const [loading, setLoading] = createSignal(true);
  const [saving, setSaving] = createSignal(false);

  onMount(async () => {
    try {
      const cfg = await getCallGraphAgentConfig();
      setEnabled(cfg.enabled);
    } catch {
      // default stays true
    } finally {
      setLoading(false);
    }
  });

  const handleToggle = async () => {
    const next = !enabled();
    setEnabled(next);
    setSaving(true);
    try {
      await setCallGraphAgentConfig({ enabled: next });
    } catch {
      setEnabled(!next); // revert on error
    } finally {
      setSaving(false);
    }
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
      <div class="flex items-center justify-between gap-4">
        <div class="min-w-0">
          <div class="text-[13px] text-zinc-100 font-medium">启用调用图指令</div>
          <div class="text-[11.5px] text-zinc-500 mt-0.5 leading-snug">
            Agent 在探索与修改代码时会读取并更新调用图。对新会话立即生效。
          </div>
        </div>
        <button
          type="button"
          role="switch"
          aria-checked={enabled()}
          disabled={saving()}
          onClick={handleToggle}
          class={`relative inline-flex h-5 w-9 shrink-0 cursor-pointer rounded-full border-2 border-transparent
            transition-colors duration-200 focus:outline-none disabled:opacity-50
            ${enabled() ? 'bg-[color:var(--accent)]' : 'bg-zinc-700'}`}
        >
          <span class={`pointer-events-none inline-block h-4 w-4 transform rounded-full bg-white shadow
            transition duration-200 ${enabled() ? 'translate-x-4' : 'translate-x-0'}`} />
        </button>
      </div>
    </Show>
  );
}

function SearchConfigForm() {
  const server = useServer();
  const [enabled, setEnabled] = createSignal(false);
  const [useRealProfile, setUseRealProfile] = createSignal(false);
  const [loading, setLoading] = createSignal(true);
  const [saving, setSaving] = createSignal(false);
  const [restartNeeded, setRestartNeeded] = createSignal(false);

  onMount(async () => {
    try {
      const cfg = await getSearchConfig();
      setEnabled(cfg.enabled);
      setUseRealProfile(cfg.useRealProfile);
    } catch {
      // defaults stay false
    } finally {
      setLoading(false);
    }
  });

  const save = async (next: { enabled: boolean; useRealProfile: boolean }) => {
    setSaving(true);
    try {
      await setSearchConfig(next);
      setRestartNeeded(true);
    } finally {
      setSaving(false);
    }
  };

  const handleToggle = async () => {
    const next = !enabled();
    setEnabled(next);
    try {
      await save({ enabled: next, useRealProfile: useRealProfile() });
    } catch {
      setEnabled(!next);
    }
  };

  const handleProfileToggle = async () => {
    const next = !useRealProfile();
    setUseRealProfile(next);
    try {
      await save({ enabled: enabled(), useRealProfile: next });
    } catch {
      setUseRealProfile(!next);
    }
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
      <div class="space-y-3">
        <div class="flex items-center justify-between gap-4">
          <div class="min-w-0">
            <div class="text-[13px] text-zinc-100 font-medium">启用 Web 搜索</div>
            <div class="text-[11.5px] text-zinc-500 mt-0.5 leading-snug">
              在服务器启动时启动无头 Chrome 桥接。构建与笔记 Agent 将获得 <code class="font-mono bg-zinc-800 px-1 rounded">deep_search</code> 与 <code class="font-mono bg-zinc-800 px-1 rounded">web_search</code> 工具。
            </div>
          </div>
          <button
            type="button"
            role="switch"
            aria-checked={enabled()}
            disabled={saving()}
            onClick={handleToggle}
            class={`relative inline-flex h-5 w-9 shrink-0 cursor-pointer rounded-full border-2 border-transparent
              transition-colors duration-200 focus:outline-none disabled:opacity-50
              ${enabled() ? 'bg-[color:var(--accent)]' : 'bg-zinc-700'}`}
          >
            <span class={`pointer-events-none inline-block h-4 w-4 transform rounded-full bg-white shadow
              transition duration-200 ${enabled() ? 'translate-x-4' : 'translate-x-0'}`} />
          </button>
        </div>
        {/* Bridge live status */}
        <Show when={enabled() && !restartNeeded()}>
          <Show
            when={server.searchRunning()}
            fallback={
              <div class="flex items-center gap-2 text-[11.5px] text-red-400 bg-red-400/10 rounded-md px-3 py-2">
                <span class="w-1.5 h-1.5 rounded-full bg-red-400 shrink-0" />
                Bridge 启动失败。请确认已安装 Node.js，并在 <code class="font-mono bg-zinc-800 px-1 rounded">~/.local/share/ogcode/search-bridge/</code> 中运行 <code class="font-mono bg-zinc-800 px-1 rounded">npx playwright install chromium</code>，然后重启。
              </div>
            }
          >
            <div class="flex items-center gap-2 text-[11.5px] text-emerald-400">
              <span class="w-1.5 h-1.5 rounded-full bg-emerald-400 shrink-0" />
              Bridge 运行中 — web_search、fetch_page 与 deep_search 工具已激活。
            </div>
          </Show>
        </Show>

        <Show when={restartNeeded()}>
          <div class="flex items-center gap-2 text-[11.5px] text-amber-400 bg-amber-400/10 rounded-md px-3 py-2">
            <svg class="w-3.5 h-3.5 shrink-0" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2">
              <path stroke-linecap="round" stroke-linejoin="round" d="M12 9v3.75m-9.303 3.376c-.866 1.5.217 3.374 1.948 3.374h14.71c1.73 0 2.813-1.874 1.948-3.374L13.949 3.378c-.866-1.5-3.032-1.5-3.898 0L2.697 16.126ZM12 15.75h.007v.008H12v-.008Z" />
            </svg>
            请重启服务器以使此更改生效。
          </div>
        </Show>
        <Show when={enabled()}>
          <div class="border-t border-zinc-800 pt-3 mt-1 space-y-3">
            {/* Real Chrome profile toggle */}
            <div class="flex items-center justify-between gap-4">
              <div class="min-w-0">
                <div class="text-[13px] text-zinc-100 font-medium">使用真实 Chrome 配置文件</div>
                <div class="text-[11.5px] text-zinc-500 mt-0.5 leading-snug">
                  使用 Chrome 的 Cookie 与登录信息以获得更好的搜索结果。启动 MiniCode 前必须<strong class="text-zinc-400">完全关闭</strong> Chrome。
                </div>
              </div>
              <button
                type="button"
                role="switch"
                aria-checked={useRealProfile()}
                disabled={saving()}
                onClick={handleProfileToggle}
                class={`relative inline-flex h-5 w-9 shrink-0 cursor-pointer rounded-full border-2 border-transparent
                  transition-colors duration-200 focus:outline-none disabled:opacity-50
                  ${useRealProfile() ? 'bg-[color:var(--accent)]' : 'bg-zinc-700'}`}
              >
                <span class={`pointer-events-none inline-block h-4 w-4 transform rounded-full bg-white shadow
                  transition duration-200 ${useRealProfile() ? 'translate-x-4' : 'translate-x-0'}`} />
              </button>
            </div>

            {/* Real profile warning */}
            <Show when={useRealProfile()}>
              <div class="flex items-center gap-2 text-[11.5px] text-amber-400 bg-amber-400/10 rounded-md px-3 py-2">
                <svg class="w-3.5 h-3.5 shrink-0" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2">
                  <path stroke-linecap="round" stroke-linejoin="round" d="M12 9v3.75m-9.303 3.376c-.866 1.5.217 3.374 1.948 3.374h14.71c1.73 0 2.813-1.874 1.948-3.374L13.949 3.378c-.866-1.5-3.032-1.5-3.898 0L2.697 16.126ZM12 15.75h.007v.008H12v-.008Z" />
                </svg>
                重启 MiniCode 前请完全关闭 Chrome。Chrome 会锁定其配置文件 — 两个进程无法同时共享。
              </div>
            </Show>
          </div>
        </Show>
      </div>
    </Show>
  );
}

function ThemePicker() {
  const themeCtx = useTheme();
  const [saving, setSaving] = createSignal(false);
  const [error, setError] = createSignal('');

  const isValidHex = (s: string) => /^#[0-9a-fA-F]{6}$/.test(s) || /^#[0-9a-fA-F]{3}$/.test(s);

  const handleInput = async (hex: string) => {
    setError('');
    if (!isValidHex(hex)) {
      setError('无效的十六进制颜色（请使用 #RRGGBB）');
      return;
    }
    setSaving(true);
    try {
      await themeCtx.setPrimaryColor(hex);
    } catch {
      setError('保存主题失败');
    } finally {
      setSaving(false);
    }
  };

  const presets = [
    { label: '蓝色', hex: '#3b82f6' },
    { label: '靛蓝', hex: '#6366f1' },
    { label: '紫色', hex: '#8b5cf6' },
    { label: '玫瑰红', hex: '#f43f5e' },
    { label: '琥珀色', hex: '#f59e0b' },
    { label: '翠绿色', hex: '#10b981' },
    { label: '青色', hex: '#06b6d4' },
    { label: '粉色', hex: '#ec4899' },
  ];

  return (
    <div class="space-y-4">
      <div class="flex items-center gap-3">
        {/* Native color picker */}
        <div class="relative">
          <input
            type="color"
            value={themeCtx.primaryColor()}
            onInput={(e) => handleInput(e.currentTarget.value)}
            disabled={saving()}
            class="w-10 h-10 rounded-lg border-2 border-[color:var(--border-default)] cursor-pointer
                   bg-transparent appearance-none [&::-webkit-color-swatch-wrapper]:p-0
                   [&::-webkit-color-swatch]:rounded-md [&::-webkit-color-swatch]:border-none"
          />
        </div>
        <div class="flex-1">
          <div class="flex items-center gap-2">
            <input
              type="text"
              value={themeCtx.primaryColor()}
              onChange={(e) => handleInput(e.currentTarget.value)}
              disabled={saving()}
              placeholder="#3b82f6"
              class="w-28 h-8 px-2.5 rounded-md border border-[color:var(--border-default)]
                     bg-[color:var(--bg-elevated)] text-[12px] font-mono text-zinc-200
                     focus:outline-none focus:border-[color:var(--accent)] transition"
            />
            <Show when={saving()}>
              <svg class="w-3.5 h-3.5 animate-spin text-zinc-500" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2.5">
                <path stroke-linecap="round" stroke-linejoin="round" d="M12 4v4m0 8v4m8-8h-4M8 12H4" />
              </svg>
            </Show>
          </div>
          <Show when={error()}>
            <p class="text-[11px] text-red-400 mt-1">{error()}</p>
          </Show>
        </div>
        {/* Live preview swatch with derived accent */}
        <div class="flex items-center gap-1.5">
          <span class="text-[11px] text-zinc-500 mr-1">预览</span>
          <span class="w-6 h-6 rounded-md border border-[color:var(--border-default)]" style={{ background: 'var(--accent)' }} />
          <span class="w-6 h-6 rounded-md border border-[color:var(--border-default)]" style={{ background: 'var(--accent-hover)' }} />
          <span class="w-6 h-6 rounded-md border border-[color:var(--border-default)]" style={{ background: 'var(--accent-soft)' }} />
          <span class="w-6 h-6 rounded-md border border-[color:var(--border-default)]" style={{ background: 'linear-gradient(var(--tint), var(--tint)) var(--bg-surface)' }} title="侧边栏色调" />
        </div>
      </div>

      {/* Preset swatches */}
      <div>
        <div class="text-[11px] text-zinc-500 mb-2">预设</div>
        <div class="flex flex-wrap gap-2">
          <For each={presets}>
            {(p) => (
              <button
                type="button"
                onClick={() => handleInput(p.hex)}
                disabled={saving()}
                title={p.label}
                class={`w-7 h-7 rounded-lg border-2 transition hover:scale-110
                  ${themeCtx.primaryColor() === p.hex
                    ? 'border-white ring-2 ring-white/20'
                    : 'border-[color:var(--border-default)] hover:border-[color:var(--border-strong)]'
                  }`}
                style={{ background: p.hex }}
              />
            )}
          </For>
        </div>
      </div>

      <div class="pt-3 mt-1 border-t border-[color:var(--border-subtle)]">
        <p class="text-[11px] text-zinc-500 leading-relaxed">
          主题按项目目录保存。从此路径重新打开 MiniCode 将自动恢复您的配色。
        </p>
      </div>
    </div>
  );
}
