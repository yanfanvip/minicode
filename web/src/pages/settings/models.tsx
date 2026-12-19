import { For, Show, createSignal, createMemo, onMount, createEffect, Index } from 'solid-js';
import { useSession } from '../../context/session';
import type { ModelInfo, ParamPolicy, ProviderConfig, RequestParamValue } from '../../api/client';
import {
  getProviderConfigs,
  setProviderConfig,
  createCustomProvider,
  deleteProviderConfig,
  refreshModels,
  setModelPreference,
} from '../../api/client';
import { PROVIDER_DEFS, providerDefsFromConfigs, type ProviderDef } from '../../lib/providers';
import { PROVIDER_PRESETS, isPresetType, presetById, presetUrlOptions, endpointIdForBaseUrl } from '../../lib/provider-presets';

interface ProviderMeta {
  label: string;
  dot: string;
  text: string;
  bg: string;
  ring: string;
}

const HIDDEN_PROVIDERS = new Set(['anthropic', 'openai', 'openrouter', 'ollama', 'openai_compat']);

const PROVIDER_META: Record<string, ProviderMeta> = {
  openai_compat: { label: 'OpenAI 兼容', dot: 'bg-amber-400', text: 'text-amber-300', bg: 'bg-amber-500/10', ring: 'ring-amber-400/20' },
  google: { label: 'Google', dot: 'bg-blue-400', text: 'text-blue-300', bg: 'bg-blue-500/10', ring: 'ring-blue-400/20' },
  mistral: { label: 'Mistral', dot: 'bg-rose-400', text: 'text-rose-300', bg: 'bg-rose-500/10', ring: 'ring-rose-400/20' },
};

const CUSTOM_WIRE_OPTIONS = [
  { value: 'openai_compat', label: '兼容 OpenAI' },
  { value: 'anthropic_compat', label: '兼容 Anthropic' },
] as const;

type CustomWireType = typeof CUSTOM_WIRE_OPTIONS[number]['value'];

function providerTypeLabel(t?: string): string {
  if (!t) return '兼容 OpenAI';
  const preset = presetById(t);
  if (preset) return preset.label;
  const opt = CUSTOM_WIRE_OPTIONS.find((o) => o.value === t);
  return opt?.label || t;
}

function baseUrlPlaceholder(t: CustomWireType): string {
  if (t === 'anthropic_compat') return 'https://api.anthropic.com';
  return 'https://api.example.com/v1';
}

function providerMeta(id: string, def?: ProviderDef): ProviderMeta {
  if (def) {
    return { label: def.label, dot: def.dot, text: 'text-zinc-300', bg: def.bg, ring: def.ring };
  }
  return PROVIDER_META[id] || { label: id, dot: 'bg-zinc-400', text: 'text-zinc-300', bg: 'bg-zinc-500/10', ring: 'ring-zinc-400/20' };
}

type Filter = 'all' | 'enabled' | 'custom';

export default function ModelsSettings() {
  const session = useSession();
  const [query, setQuery] = createSignal('');
  const [filter, setFilter] = createSignal<Filter>('all');
  const [providerExpanded, setProviderExpanded] = createSignal<Record<string, boolean>>({});
  const [modelsExpanded, setModelsExpanded] = createSignal<Record<string, boolean>>({});
  const [credEditOpen, setCredEditOpen] = createSignal<Record<string, boolean>>({});
  const [addModelFor, setAddModelFor] = createSignal<string | null>(null);
  const [addModelId, setAddModelId] = createSignal('');
  const [addModelName, setAddModelName] = createSignal('');
  const [addModelError, setAddModelError] = createSignal('');

  const [configs, setConfigs] = createSignal<Record<string, ProviderConfig>>({});
  const [providerList, setProviderList] = createSignal<ProviderDef[]>(
    PROVIDER_DEFS.filter((p) => !HIDDEN_PROVIDERS.has(p.id)),
  );
  const [providersLoading, setProvidersLoading] = createSignal(true);

  const [addProviderOpen, setAddProviderOpen] = createSignal(false);
  const [addProviderType, setAddProviderType] = createSignal(PROVIDER_PRESETS[0]?.id || 'bailian');
  const [presetEndpointId, setPresetEndpointId] = createSignal('');
  const [presetBaseURL, setPresetBaseURL] = createSignal('');
  const [customName, setCustomName] = createSignal('');
  const [customBaseURL, setCustomBaseURL] = createSignal('');
  const [customAPIKey, setCustomAPIKey] = createSignal('');
  const [customType, setCustomType] = createSignal<CustomWireType>('openai_compat');
  const [customError, setCustomError] = createSignal('');
  const [customSaving, setCustomSaving] = createSignal(false);

  const isCustomAdd = () => addProviderType() === 'custom';

  const syncPresetEndpoint = (typeId: string, endpointId?: string) => {
    const preset = presetById(typeId);
    if (!preset) return;
    const opts = presetUrlOptions(preset);
    const opt = opts.find((o) => o.id === endpointId) || opts[0];
    setPresetEndpointId(opt.id);
    setPresetBaseURL(opt.baseUrl);
  };

  createEffect(() => {
    if (!isCustomAdd()) syncPresetEndpoint(addProviderType());
  });

  const reloadProviders = async () => {
    const list = await getProviderConfigs();
    const map: Record<string, ProviderConfig> = {};
    for (const c of list) map[c.providerId] = c;
    setConfigs(map);
    const defs = providerDefsFromConfigs(list).filter((d) => !HIDDEN_PROVIDERS.has(d.id));
    setProviderList(defs);
  };

  onMount(async () => {
    try {
      await reloadProviders();
    } finally {
      setProvidersLoading(false);
    }
  });

  const visibleProviders = createMemo(() => providerList());

  const filteredModels = createMemo(() => {
    const q = query().trim().toLowerCase();
    const f = filter();
    return session.models().filter((m) => {
      if (HIDDEN_PROVIDERS.has(m.providerId)) return false;
      if (f === 'enabled' && !m.enabled) return false;
      if (f === 'custom' && !m.isCustom) return false;
      if (!q) return true;
      const def = visibleProviders().find((d) => d.id === m.providerId);
      const label = def?.label || PROVIDER_META[m.providerId]?.label || m.providerId;
      return (
        m.name.toLowerCase().includes(q) ||
        m.id.toLowerCase().includes(q) ||
        label.toLowerCase().includes(q)
      );
    });
  });

  const grouped = createMemo(() => {
    const map = new Map<string, ModelInfo[]>();
    for (const def of visibleProviders()) {
      map.set(def.id, []);
    }
    for (const m of filteredModels()) {
      const list = map.get(m.providerId) || [];
      list.push(m);
      map.set(m.providerId, list);
    }
    const q = query().trim().toLowerCase();
    return [...map.entries()]
      .filter(([pid, models]) => {
        if (!q) return true;
        if (models.length > 0) return true;
        const def = visibleProviders().find((d) => d.id === pid);
        const label = def?.label || pid;
        return label.toLowerCase().includes(q) || pid.toLowerCase().includes(q);
      })
      .sort(([a], [b]) => {
        const la = visibleProviders().find((d) => d.id === a)?.label || a;
        const lb = visibleProviders().find((d) => d.id === b)?.label || b;
        return la.localeCompare(lb);
      });
  });

  const totals = createMemo(() => {
    const visible = session.models().filter((m) => !HIDDEN_PROVIDERS.has(m.providerId));
    return {
      total: visible.length,
      enabled: visible.filter((m) => m.enabled).length,
      custom: visible.filter((m) => m.isCustom).length,
      providers: visibleProviders().length,
    };
  });

  const handleToggle = (m: ModelInfo) => session.toggleModel(m, !m.enabled);

  const handleRemove = async (m: ModelInfo) => {
    if (!confirm(`移除「${m.name}」？这将删除该自定义模型。`)) return;
    await session.removeCustomModel(m.id);
  };

  const handleAddModel = async (providerId: string) => {
    const id = addModelId().trim();
    const name = addModelName().trim() || id;
    if (!id) {
      setAddModelError('模型名称为必填项');
      return;
    }
    try {
      await session.addCustomModel(id, providerId, name);
      setAddModelId('');
      setAddModelName('');
      setAddModelError('');
      setAddModelFor(null);
    } catch (e: any) {
      setAddModelError(e.message || '添加模型失败');
    }
  };

  const handleAddCustomProvider = async () => {
    setCustomError('');
    setCustomSaving(true);
    try {
      if (isCustomAdd()) {
        await createCustomProvider({
          name: customName().trim(),
          baseUrl: customBaseURL().trim(),
          apiKey: customAPIKey().trim(),
          providerType: customType(),
        });
      } else {
        const url = presetBaseURL().trim();
        if (!url) {
          setCustomError('Base URL 不能为空');
          return;
        }
        await createCustomProvider({
          providerType: addProviderType(),
          apiKey: customAPIKey().trim(),
          baseUrl: url,
        });
      }
      setCustomName('');
      setCustomBaseURL('');
      setPresetBaseURL('');
      setPresetEndpointId('');
      setCustomAPIKey('');
      setCustomType('openai_compat');
      setAddProviderType(PROVIDER_PRESETS[0]?.id || 'bailian');
      setAddProviderOpen(false);
      await reloadProviders();
      await refreshModels();
      await session.refreshModels();
    } catch (e: any) {
      setCustomError(e?.message || '添加提供商失败');
    } finally {
      setCustomSaving(false);
    }
  };

  const handleDeleteCustom = async (id: string) => {
    if (!confirm('移除此自定义提供商？')) return;
    await deleteProviderConfig(id);
    await reloadProviders();
    await refreshModels();
    await session.refreshModels();
  };

  const toggleProvider = (pid: string) => {
    const next = !providerExpanded()[pid];
    setProviderExpanded({ ...providerExpanded(), [pid]: next });
    if (!next) {
      setCredEditOpen({ ...credEditOpen(), [pid]: false });
    }
  };

  const toggleCredEdit = (pid: string) => {
    setCredEditOpen({ ...credEditOpen(), [pid]: !credEditOpen()[pid] });
  };

  const toggleModels = (pid: string) => {
    setModelsExpanded({ ...modelsExpanded(), [pid]: !modelsExpanded()[pid] });
  };

  return (
    <div class="page-shell-full">
      <header class="mb-6">
        <h1 class="text-2xl font-semibold tracking-tight text-zinc-50">模型</h1>
        <p class="text-[13px] text-zinc-500 mt-1.5">
          配置 API 端点、管理各提供商下的模型，并将任一已启用模型设为默认。
        </p>
      </header>

      {/* Stats */}
      <div class="grid grid-cols-3 gap-px rounded-xl overflow-hidden bg-[color:var(--border-subtle)] mb-6">
        <StatCell label="已启用" value={totals().enabled} hint={`共 ${totals().total} 个`} />
        <StatCell label="可用" value={totals().total} hint={`${totals().providers} 个提供商`} />
        <StatCell label="自定义" value={totals().custom} hint="用户添加" />
      </div>

      {/* Search + filter + add provider */}
      <div class="flex flex-col sm:flex-row sm:items-center gap-3 mb-4">
        <div class="relative flex-1">
          <svg class="w-3.5 h-3.5 text-zinc-500 absolute left-3 top-1/2 -translate-y-1/2 pointer-events-none" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2">
            <path stroke-linecap="round" stroke-linejoin="round" d="M21 21l-4.35-4.35M17 10a7 7 0 11-14 0 7 7 0 0114 0z" />
          </svg>
          <input
            type="text"
            value={query()}
            onInput={(e) => setQuery(e.currentTarget.value)}
            placeholder="搜索模型、提供商…"
            class="w-full h-9 pl-9 pr-3 rounded-lg bg-[color:var(--bg-surface)] border border-[color:var(--border-subtle)]
                   text-[12.5px] text-zinc-200 placeholder-zinc-500
                   focus:outline-none focus:border-[color:var(--border-strong)] transition"
          />
        </div>
        <div class="flex items-center gap-2 shrink-0">
          <div class="flex items-center p-0.5 rounded-lg bg-[color:var(--bg-surface)] border border-[color:var(--border-subtle)]">
            <FilterPill active={filter() === 'all'} onClick={() => setFilter('all')}>全部</FilterPill>
            <FilterPill active={filter() === 'enabled'} onClick={() => setFilter('enabled')}>已启用</FilterPill>
            <FilterPill active={filter() === 'custom'} onClick={() => setFilter('custom')}>自定义</FilterPill>
          </div>
          <button
            type="button"
            onClick={() => { setAddProviderOpen(true); setCustomError(''); }}
            class="h-9 px-3.5 bg-[color:var(--accent)] hover:bg-[color:var(--accent-hover)]
                   text-white text-[12.5px] font-medium rounded-lg flex items-center gap-1.5 transition shadow-sm whitespace-nowrap"
          >
            <svg class="w-3.5 h-3.5" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2.5">
              <path stroke-linecap="round" stroke-linejoin="round" d="M12 4v16m8-8H4" />
            </svg>
            添加提供商
          </button>
        </div>
      </div>

      {/* Add provider form */}
      <Show when={addProviderOpen()}>
        <div class="mb-5 rounded-xl border border-[color:var(--border-default)] bg-[color:var(--bg-surface)] overflow-hidden">
          <div class="px-5 py-3.5 border-b border-[color:var(--border-subtle)] flex items-center justify-between">
            <div>
              <div class="text-[13px] font-semibold text-zinc-100">添加提供商</div>
              <div class="text-[11px] text-zinc-500 mt-0.5">选择内置服务商并配置端点（支持 Coding Plan / Token Plan），或添加自定义兼容端点</div>
            </div>
            <button type="button" onClick={() => setAddProviderOpen(false)} class="w-7 h-7 rounded-md text-zinc-500 hover:text-zinc-200 hover:bg-[color:var(--bg-hover)] flex items-center justify-center">
              <svg class="w-4 h-4" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2"><path stroke-linecap="round" stroke-linejoin="round" d="M6 18L18 6M6 6l12 12" /></svg>
            </button>
          </div>
          <div class="px-5 py-4 space-y-3">
            <ProviderFormFields
              mode="add"
              providerType={addProviderType()}
              onProviderTypeChange={setAddProviderType}
              presetEndpointId={presetEndpointId()}
              onPresetEndpointIdChange={(id) => {
                setPresetEndpointId(id);
                const preset = presetById(addProviderType());
                const opt = preset && presetUrlOptions(preset).find((o) => o.id === id);
                if (opt) setPresetBaseURL(opt.baseUrl);
              }}
              baseURL={isCustomAdd() ? customBaseURL() : presetBaseURL()}
              onBaseURLChange={(v) => (isCustomAdd() ? setCustomBaseURL(v) : setPresetBaseURL(v))}
              displayName={customName()}
              onDisplayNameChange={setCustomName}
              wireType={customType()}
              onWireTypeChange={setCustomType}
              apiKey={customAPIKey()}
              onApiKeyChange={setCustomAPIKey}
              baseUrlPlaceholder={baseUrlPlaceholder(customType())}
            />
            <Show when={customError()}>
              <p class="text-[11px] text-red-400">{customError()}</p>
            </Show>
            <div class="flex justify-end gap-2">
              <button type="button" onClick={() => setAddProviderOpen(false)} class="h-8 px-3 text-[12px] text-zinc-300 hover:bg-[color:var(--bg-hover)] rounded-lg">取消</button>
              <button type="button" onClick={handleAddCustomProvider} disabled={customSaving()} class="h-8 px-3 text-[12px] font-medium rounded-lg bg-[color:var(--accent)] text-[color:var(--on-primary)] disabled:opacity-50">
                {customSaving() ? '添加中…' : '添加提供商'}
              </button>
            </div>
          </div>
        </div>
      </Show>

      {/* Provider accordion */}
      <Show when={!providersLoading()} fallback={<div class="text-[12px] text-zinc-500 py-8 text-center">加载提供商…</div>}>
        <div class="space-y-4">
          <For each={grouped()}>
            {([pid, models]) => {
              const def = () => visibleProviders().find((d) => d.id === pid);
              const meta = () => providerMeta(pid, def());
              const cfg = () => configs()[pid];
              const enabledCount = () => models.filter((m) => m.enabled).length;
              const isProvExpanded = () => !!providerExpanded()[pid];
              const isModelsOpen = () => !!modelsExpanded()[pid];
              const isCredEditing = () => !!credEditOpen()[pid];
              return (
                <section class="rounded-xl border border-[color:var(--border-subtle)] bg-[color:var(--bg-surface)] overflow-hidden">
                  <div class="w-full px-4 py-3 flex items-center gap-2 hover:bg-[color:var(--bg-hover)]/40 transition">
                    <button
                      type="button"
                      onClick={() => toggleProvider(pid)}
                      class="flex items-center gap-3 flex-1 min-w-0 text-left"
                    >
                      <div class={`w-8 h-8 rounded-lg ${meta().bg} flex items-center justify-center ring-1 ${meta().ring} shrink-0`}>
                        <span class={`w-2 h-2 rounded-full ${meta().dot}`} />
                      </div>
                      <div class="flex-1 min-w-0">
                        <div class="flex items-center gap-2 flex-wrap">
                          <span class="text-[13.5px] font-semibold text-zinc-100">{meta().label}</span>
                          <Show when={def()?.isCustom || cfg()?.isCustom}>
                            <Badge tone="violet">{providerTypeLabel(cfg()?.providerType)}</Badge>
                          </Show>
                        </div>
                        <div class="text-[11px] text-zinc-500 mt-0.5">
                          {enabledCount()} / {models.length} 模型已启用
                        </div>
                      </div>
                    </button>
                    <Show when={isProvExpanded()}>
                      <button
                        type="button"
                        onClick={() => toggleCredEdit(pid)}
                        class="h-7 px-2.5 text-[11px] font-medium text-zinc-400 hover:text-zinc-100
                               hover:bg-[color:var(--bg-hover)] rounded-md shrink-0 transition"
                      >
                        {isCredEditing() ? '收起配置' : '修改'}
                      </button>
                    </Show>
                    <button
                      type="button"
                      onClick={() => toggleProvider(pid)}
                      class="w-8 h-8 flex items-center justify-center shrink-0 rounded-md hover:bg-[color:var(--bg-hover)] transition"
                      aria-label={isProvExpanded() ? '收起' : '展开'}
                    >
                      <svg class={`w-4 h-4 text-zinc-500 transition-transform ${isProvExpanded() ? '' : '-rotate-90'}`} fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2">
                        <path stroke-linecap="round" stroke-linejoin="round" d="M19 9l-7 7-7-7" />
                      </svg>
                    </button>
                  </div>

                  <Show when={isProvExpanded()}>
                    <div class="border-t border-[color:var(--border-subtle)]">
                      <Show when={isCredEditing()}>
                        <ProviderCredForm
                          def={def() ?? { id: pid, label: meta().label, dot: meta().dot, bg: meta().bg, ring: meta().ring, hasBaseURL: true, supportsEmbed: true, isCustom: pid.startsWith('custom/') }}
                          config={cfg()}
                          onSaved={async (c) => {
                            setConfigs({ ...configs(), [pid]: c });
                            await refreshModels();
                            await session.refreshModels();
                            setCredEditOpen({ ...credEditOpen(), [pid]: false });
                          }}
                          onDelete={def()?.isCustom ? () => handleDeleteCustom(pid) : undefined}
                        />
                      </Show>

                      {/* Model list toggle — collapsed by default */}
                      <div class={isCredEditing() ? 'border-t border-[color:var(--border-subtle)]' : ''}>
                        <button
                          type="button"
                          onClick={() => toggleModels(pid)}
                          class="w-full px-4 py-2.5 flex items-center justify-between hover:bg-[color:var(--bg-hover)]/30 transition text-left"
                        >
                          <span class="text-[12px] font-medium text-zinc-300">模型列表 ({models.length})</span>
                          <svg class={`w-3.5 h-3.5 text-zinc-500 transition-transform ${isModelsOpen() ? '' : '-rotate-90'}`} fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2">
                            <path stroke-linecap="round" stroke-linejoin="round" d="M19 9l-7 7-7-7" />
                          </svg>
                        </button>

                        <Show when={isModelsOpen()}>
                          <div class="divide-y divide-[color:var(--border-subtle)] border-t border-[color:var(--border-subtle)]">
                            <For each={models}>
                              {(m) => (
                                <ModelRow model={m} onToggle={() => handleToggle(m)} onRemove={() => handleRemove(m)} />
                              )}
                            </For>
                            <Show when={models.length === 0}>
                              <div class="px-4 py-6 text-center text-[12px] text-zinc-500">暂无模型，可在下方添加</div>
                            </Show>
                          </div>
                        </Show>

                        {/* Add model per provider */}
                        <div class="px-4 py-3 border-t border-[color:var(--border-subtle)] bg-[color:var(--bg-elevated)]/20">
                          <Show
                            when={addModelFor() === pid}
                            fallback={
                              <button
                                type="button"
                                onClick={() => {
                                  setAddModelFor(pid);
                                  setAddModelId('');
                                  setAddModelName('');
                                  setAddModelError('');
                                  setModelsExpanded({ ...modelsExpanded(), [pid]: true });
                                }}
                                class="h-8 px-3 text-[12px] font-medium text-[color:var(--accent)] hover:bg-[color:var(--accent-soft)] rounded-lg transition"
                              >
                                + 添加模型
                              </button>
                            }
                          >
                            <div class="space-y-2">
                              <div class="grid grid-cols-1 sm:grid-cols-2 gap-2">
                                <FormField label="模型名称 / ID" required>
                                  <input
                                    type="text"
                                    value={addModelId()}
                                    onInput={(e) => setAddModelId(e.currentTarget.value)}
                                    placeholder="例如 qwen3 或 gpt-4o-mini"
                                    class="w-full h-8 px-2.5 rounded-md border border-[color:var(--border-default)] bg-[color:var(--bg-elevated)] text-[12px] text-zinc-100 font-mono"
                                  />
                                </FormField>
                                <FormField label="显示名称" hint="可选">
                                  <input
                                    type="text"
                                    value={addModelName()}
                                    onInput={(e) => setAddModelName(e.currentTarget.value)}
                                    placeholder="留空则同模型 ID"
                                    class="w-full h-8 px-2.5 rounded-md border border-[color:var(--border-default)] bg-[color:var(--bg-elevated)] text-[12px] text-zinc-100"
                                  />
                                </FormField>
                              </div>
                              <Show when={addModelError()}>
                                <p class="text-[11px] text-red-400">{addModelError()}</p>
                              </Show>
                              <div class="flex justify-end gap-2">
                                <button type="button" onClick={() => setAddModelFor(null)} class="h-7 px-2.5 text-[11px] text-zinc-400 hover:bg-[color:var(--bg-hover)] rounded-md">取消</button>
                                <button type="button" onClick={() => handleAddModel(pid)} class="h-7 px-3 text-[11px] font-medium bg-[color:var(--accent)] text-[color:var(--on-primary)] rounded-md">添加</button>
                              </div>
                            </div>
                          </Show>
                        </div>
                      </div>
                    </div>
                  </Show>
                </section>
              );
            }}
          </For>

          <Show when={grouped().length === 0}>
            <div class="rounded-xl border border-dashed border-[color:var(--border-default)] bg-[color:var(--bg-surface)]/50 py-16 text-center">
              <div class="text-[13px] text-zinc-300 font-medium">没有符合筛选条件的提供商</div>
              <div class="text-[12px] text-zinc-500 mt-1">请调整搜索关键词，或添加自定义提供商。</div>
            </div>
          </Show>
        </div>
      </Show>
    </div>
  );
}

function ProviderFormFields(props: {
  mode: 'add' | 'edit';
  providerType: string;
  onProviderTypeChange?: (v: string) => void;
  presetEndpointId: string;
  onPresetEndpointIdChange: (id: string) => void;
  baseURL: string;
  onBaseURLChange: (v: string) => void;
  displayName?: string;
  onDisplayNameChange?: (v: string) => void;
  wireType?: CustomWireType;
  onWireTypeChange?: (v: CustomWireType) => void;
  apiKey: string;
  onApiKeyChange: (v: string) => void;
  apiKeyPlaceholder?: string;
  baseUrlPlaceholder?: string;
  envKeySet?: boolean;
}) {
  const isAddCustom = () => props.mode === 'add' && props.providerType === 'custom';
  const isEditCustom = () => props.mode === 'edit' && !isPresetType(props.providerType);
  const isCustomWire = () => isAddCustom() || isEditCustom();
  const preset = () => (isCustomWire() ? undefined : presetById(props.providerType));
  const fieldCls = 'w-full h-9 px-3 rounded-lg bg-[color:var(--bg-elevated)] border border-[color:var(--border-default)] text-[12.5px] text-zinc-100';
  const readonlyCls = `${fieldCls} opacity-70 cursor-not-allowed text-zinc-400`;

  const providerTypeReadonlyLabel = () => {
    if (isPresetType(props.providerType)) return providerTypeLabel(props.providerType);
    return '自定义';
  };

  return (
    <>
      <FormField label="提供商类型" required>
        <Show
          when={props.mode === 'add'}
          fallback={
            <input type="text" readonly disabled value={providerTypeReadonlyLabel()} class={readonlyCls} />
          }
        >
          <select
            value={props.providerType}
            onChange={(e) => props.onProviderTypeChange?.(e.currentTarget.value)}
            class={fieldCls}
          >
            <For each={PROVIDER_PRESETS}>{(p) => <option value={p.id}>{p.label}</option>}</For>
            <option value="custom">自定义</option>
          </select>
        </Show>
      </FormField>

      <Show
        when={isCustomWire()}
        fallback={
          <>
            <FormField label="端点类型">
              <select
                value={props.presetEndpointId}
                onChange={(e) => props.onPresetEndpointIdChange(e.currentTarget.value)}
                class={fieldCls}
              >
                <For each={preset() ? presetUrlOptions(preset()!) : []}>
                  {(o) => <option value={o.id}>{o.label}</option>}
                </For>
              </select>
            </FormField>
            <FormField label="Base URL" required hint="选择端点类型后自动填充，可按需修改">
              <input
                type="text"
                value={props.baseURL}
                onInput={(e) => props.onBaseURLChange(e.currentTarget.value)}
                placeholder="https://..."
                class={`${fieldCls} font-mono`}
              />
            </FormField>
            <FormField label="API Key" hint="部分本地服务可选">
              <input
                type="password"
                value={props.apiKey === '__SET__' ? '' : props.apiKey}
                onInput={(e) => props.onApiKeyChange(e.currentTarget.value)}
                placeholder={props.apiKeyPlaceholder ?? 'sk-...'}
                class={`${fieldCls} font-mono`}
              />
            </FormField>
          </>
        }
      >
        <div class="grid grid-cols-1 sm:grid-cols-3 gap-3">
          <FormField label="显示名称" required>
            <input
              type="text"
              value={props.displayName ?? ''}
              onInput={(e) => props.onDisplayNameChange?.(e.currentTarget.value)}
              placeholder="My API"
              class={fieldCls}
            />
          </FormField>
          <FormField label="协议类型" required>
            <Show
              when={props.mode === 'add'}
              fallback={
                <input
                  type="text"
                  readonly
                  disabled
                  value={providerTypeLabel(props.wireType)}
                  class={readonlyCls}
                />
              }
            >
              <select
                value={props.wireType}
                onChange={(e) => props.onWireTypeChange?.(e.currentTarget.value as CustomWireType)}
                class={fieldCls}
              >
                <For each={CUSTOM_WIRE_OPTIONS}>{(o) => <option value={o.value}>{o.label}</option>}</For>
              </select>
            </Show>
          </FormField>
          <FormField label="Base URL" required>
            <input
              type="text"
              value={props.baseURL}
              onInput={(e) => props.onBaseURLChange(e.currentTarget.value)}
              placeholder={props.baseUrlPlaceholder ?? 'https://api.example.com/v1'}
              class={`${fieldCls} font-mono`}
            />
          </FormField>
        </div>
        <FormField label="API Key" hint="本地端点可选">
          <input
            type="password"
            value={props.apiKey === '__SET__' ? '' : props.apiKey}
            onInput={(e) => props.onApiKeyChange(e.currentTarget.value)}
            placeholder={props.apiKeyPlaceholder ?? 'sk-...'}
            class={`${fieldCls} font-mono`}
          />
        </FormField>
      </Show>

      <Show when={props.mode === 'edit' && props.envKeySet}>
        <div class="text-[11px] text-sky-300 bg-sky-500/8 border border-sky-500/20 rounded-lg px-3 py-2">
          Key 已通过环境变量生效，可在下方覆盖。
        </div>
      </Show>
    </>
  );
}

function ProviderCredForm(props: {
  def: ProviderDef;
  config: ProviderConfig | undefined;
  onSaved: (c: ProviderConfig) => void;
  onDelete?: () => void;
}) {
  const [apiKey, setApiKey] = createSignal('');
  const [baseURL, setBaseURL] = createSignal('');
  const [displayName, setDisplayName] = createSignal('');
  const [presetEndpointId, setPresetEndpointId] = createSignal('');
  const [saving, setSaving] = createSignal(false);
  const [error, setError] = createSignal('');
  const [saved, setSaved] = createSignal(false);
  const [dropKeys, setDropKeys] = createSignal<string[]>([]);
  const [policySetRows, setPolicySetRows] = createSignal<PolicySetRow[]>([]);
  const [reasoningCtx, setReasoningCtx] = createSignal<string>('auto');

  const providerType = () => props.config?.providerType || 'openai_compat';
  const isPreset = () => isPresetType(providerType());

  createEffect(() => {
    const cfg = props.config;
    setApiKey(cfg?.apiKey || '');
    setBaseURL(cfg?.baseUrl || '');
    setDisplayName(cfg?.displayName || '');
    const pt = cfg?.providerType || '';
    const preset = presetById(pt);
    if (preset) {
      setPresetEndpointId(endpointIdForBaseUrl(preset, cfg?.baseUrl || preset.baseUrl));
    }
    const pp = cfg?.paramPolicy;
    setDropKeys(pp?.drop ? [...pp.drop] : []);
    setPolicySetRows(
      pp?.set
        ? Object.entries(pp.set).map(([key, value]) => ({ key, value: JSON.stringify(value) }))
        : [],
    );
    setReasoningCtx(cfg?.reasoningContext || 'auto');
  });

  const buildParamPolicy = (): { policy?: ParamPolicy; error: string } => {
    const drop = dropKeys().map((k) => k.trim()).filter((k) => k !== '');
    const set: Record<string, unknown> = {};
    const seen = new Set<string>();
    for (const key of drop) {
      if (!PARAM_KEY_RE.test(key)) return { error: `参数名 “${key}” 不合法` };
      if (PROTECTED_POLICY_KEYS.has(key)) return { error: `“${key}” 受保护，不可修改` };
      if (seen.has(key)) return { error: `参数名 “${key}” 重复` };
      seen.add(key);
    }
    for (const row of policySetRows()) {
      const key = row.key.trim();
      const raw = row.value.trim();
      if (key === '' && raw === '') continue;
      if (key === '') return { error: '覆写参数名不能为空' };
      if (!PARAM_KEY_RE.test(key)) return { error: `参数名 “${key}” 不合法` };
      if (PROTECTED_POLICY_KEYS.has(key)) return { error: `“${key}” 受保护，不可修改` };
      if (seen.has(key)) return { error: `参数名 “${key}” 不能同时被屏蔽和覆写` };
      seen.add(key);
      let parsed: unknown;
      try {
        parsed = JSON.parse(raw === '' ? 'null' : raw);
      } catch {
        return { error: `参数 “${key}” 的值不是合法 JSON` };
      }
      set[key] = parsed;
    }
    return { policy: { drop, set }, error: '' };
  };

  const handleSave = async () => {
    setError('');
    setSaved(false);
    const url = baseURL().trim();
    if (!url) {
      setError('Base URL 不能为空');
      return;
    }
    if (!isPreset() && !displayName().trim()) {
      setError('显示名称不能为空');
      return;
    }
    const { policy, error: policyErr } = buildParamPolicy();
    if (policyErr) {
      setError(policyErr);
      return;
    }
    setSaving(true);
    try {
      const savedCfg = await setProviderConfig(props.def.id, {
        apiKey: apiKey(),
        baseUrl: url,
        displayName: isPreset() ? props.config?.displayName : displayName().trim(),
        providerType: providerType(),
        paramPolicy: policy,
        reasoningContext: reasoningCtx(),
      });
      props.onSaved(savedCfg);
      setSaved(true);
      setTimeout(() => setSaved(false), 3000);
    } catch {
      setError('保存失败');
    } finally {
      setSaving(false);
    }
  };

  const dbKeySet = () => props.config?.apiKey === '__SET__';
  const envKeySet = () => !!props.config?.envKeySet;
  const isSet = () => dbKeySet() || envKeySet();

  return (
    <div class="px-4 py-4 space-y-3 bg-[color:var(--bg-elevated)]/30">
      <div class="flex items-center justify-between gap-2">
        <span class="text-[11px] text-zinc-500">提供商配置</span>
        <span class={`text-[11px] flex items-center gap-1.5 ${isSet() ? 'text-emerald-400' : 'text-zinc-600'}`}>
          <span class={`w-1.5 h-1.5 rounded-full ${isSet() ? 'bg-emerald-400' : 'bg-zinc-600'}`} />
          {isSet() ? '已配置' : '未配置'}
        </span>
      </div>

      <ProviderFormFields
        mode="edit"
        providerType={providerType()}
        presetEndpointId={presetEndpointId()}
        onPresetEndpointIdChange={(id) => {
          setPresetEndpointId(id);
          const preset = presetById(providerType());
          const opt = preset && presetUrlOptions(preset).find((o) => o.id === id);
          if (opt) setBaseURL(opt.baseUrl);
        }}
        baseURL={baseURL()}
        onBaseURLChange={setBaseURL}
        displayName={displayName()}
        onDisplayNameChange={setDisplayName}
        wireType={(providerType() as CustomWireType) || 'openai_compat'}
        apiKey={apiKey()}
        onApiKeyChange={setApiKey}
        apiKeyPlaceholder={dbKeySet() ? '留空以保留现有 Key' : 'sk-…'}
        baseUrlPlaceholder={
          presetById(providerType())?.baseUrl
          ?? baseUrlPlaceholder(providerType() as CustomWireType)
        }
        envKeySet={envKeySet()}
      />

      <FormField label="提交思考内容到上下文" hint="控制 assistant 历史是否携带思考内容">
        <select
          value={reasoningCtx()}
          onChange={(e) => setReasoningCtx(e.currentTarget.value)}
          class="w-full h-9 px-3 rounded-lg bg-[color:var(--bg-elevated)] border border-[color:var(--border-default)] text-[12.5px] text-zinc-100"
        >
          <option value="auto">自动（按端点兼容性）</option>
          <option value="on">开启（思考内容装入上下文）</option>
          <option value="off">关闭（不装入思考内容）</option>
        </select>
      </FormField>

      <ParamPolicyEditor
        dropKeys={dropKeys()}
        setRows={policySetRows()}
        onDropKeysChange={setDropKeys}
        onSetRowsChange={setPolicySetRows}
      />

      <div class="flex items-center justify-between gap-3 pt-1">
        <Show when={error()}><p class="text-[11px] text-red-400">{error()}</p></Show>
        <Show when={saved() && !error()}><p class="text-[11px] text-emerald-400">已保存</p></Show>
        <div class="flex items-center gap-2 ml-auto shrink-0">
          <Show when={props.onDelete}>
            <button type="button" onClick={props.onDelete} class="h-8 px-3 text-[12px] text-red-400 hover:bg-red-500/10 rounded-lg">移除</button>
          </Show>
          <button type="button" onClick={handleSave} disabled={saving()} class="h-8 px-4 text-[12px] font-medium rounded-lg bg-[color:var(--accent)] text-[color:var(--on-primary)] disabled:opacity-50">
            {saving() ? '保存中…' : '保存'}
          </button>
        </div>
      </div>
    </div>
  );
}

// Keys a ParamPolicy may never touch (mirrors provider.ProtectedParamKeys).
const PROTECTED_POLICY_KEYS = new Set(['messages', 'stream']);

interface PolicySetRow {
  key: string;
  value: string; // raw JSON text
}

function ParamPolicyEditor(props: {
  dropKeys: string[];
  setRows: PolicySetRow[];
  onDropKeysChange: (keys: string[]) => void;
  onSetRowsChange: (rows: PolicySetRow[]) => void;
}) {
  const [dropInput, setDropInput] = createSignal('');

  const addDropKey = () => {
    const key = dropInput().trim();
    if (key === '' || props.dropKeys.includes(key)) {
      setDropInput('');
      return;
    }
    props.onDropKeysChange([...props.dropKeys, key]);
    setDropInput('');
  };

  const updateSetRow = (idx: number, patch: Partial<PolicySetRow>) => {
    props.onSetRowsChange(props.setRows.map((r, i) => (i === idx ? { ...r, ...patch } : r)));
  };

  return (
    <div class="space-y-2 pt-3 border-t border-[color:var(--border-subtle)]">
      <div>
        <span class="text-[11px] text-zinc-500">请求参数策略</span>
        <p class="text-[11px] text-zinc-600 mt-0.5 leading-relaxed">
          对该提供商的请求体移除或覆写参数（messages / stream 除外），用于兼容不支持某些字段的代理端点。覆写值支持嵌套 JSON，如 0.7、"low"、{'{"type":"disabled"}'}。
        </p>
      </div>

      <div class="flex flex-wrap items-center gap-1.5">
        <For each={props.dropKeys}>
          {(key) => (
            <span class="inline-flex items-center gap-1 h-6 px-2 rounded-md bg-red-500/10 border border-red-500/20 text-[11px] text-red-300 font-mono">
              {key}
              <button
                type="button"
                onClick={() => props.onDropKeysChange(props.dropKeys.filter((k) => k !== key))}
                class="text-red-400/70 hover:text-red-300"
                aria-label={`移除 ${key}`}
              >
                ×
              </button>
            </span>
          )}
        </For>
        <input
          type="text"
          value={dropInput()}
          onInput={(e) => setDropInput(e.currentTarget.value)}
          onKeyDown={(e) => {
            if (e.key === 'Enter') {
              e.preventDefault();
              addDropKey();
            }
          }}
          onBlur={addDropKey}
          placeholder="屏蔽参数名，回车添加"
          class="h-6 px-2 min-w-[140px] rounded-md bg-transparent border border-[color:var(--border-default)] text-[11px] text-zinc-200 font-mono placeholder:text-zinc-600 focus:outline-none focus:border-[color:var(--accent)]"
        />
      </div>

      <For each={props.setRows}>
        {(row, idx) => (
          <div class="flex items-center gap-2">
            <input
              type="text"
              value={row.key}
              onInput={(e) => updateSetRow(idx(), { key: e.currentTarget.value })}
              placeholder="参数名"
              class="h-8 w-[160px] px-2.5 rounded-md bg-transparent border border-[color:var(--border-default)] text-[11.5px] text-zinc-200 font-mono placeholder:text-zinc-600 focus:outline-none focus:border-[color:var(--accent)]"
            />
            <input
              type="text"
              value={row.value}
              onInput={(e) => updateSetRow(idx(), { value: e.currentTarget.value })}
              placeholder='JSON 值，如 0.7、"low"、{"type":"disabled"}'
              class="flex-1 h-8 px-2.5 rounded-md bg-transparent border border-[color:var(--border-default)] text-[11.5px] text-zinc-200 font-mono placeholder:text-zinc-600 focus:outline-none focus:border-[color:var(--accent)]"
            />
            <button
              type="button"
              onClick={() => props.onSetRowsChange(props.setRows.filter((_, i) => i !== idx()))}
              class="w-8 h-8 flex items-center justify-center rounded-md text-zinc-500 hover:text-red-400 hover:bg-red-500/10 transition shrink-0"
              aria-label="移除"
            >
              <svg class="w-3.5 h-3.5" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="1.8"><path stroke-linecap="round" stroke-linejoin="round" d="M19 7l-.867 12.142A2 2 0 0116.138 21H7.862a2 2 0 01-1.995-1.858L5 7m5 4v6m4-6v6m1-10V4a1 1 0 00-1-1h-4a1 1 0 00-1 1v3M4 7h16" /></svg>
            </button>
          </div>
        )}
      </For>
      <button
        type="button"
        onClick={() => props.onSetRowsChange([...props.setRows, { key: '', value: '' }])}
        class="h-7 px-2.5 rounded-md text-[11px] font-medium text-zinc-400 hover:text-[color:var(--accent)] hover:bg-[color:var(--accent-soft)] transition"
      >
        + 添加覆写参数
      </button>
    </div>
  );
}

const PREFILL_PARAM_KEYS = ['temperature', 'top_p', 'min_p', 'frequency_penalty', 'presence_penalty'] as const;
const RESERVED_PARAM_KEYS = new Set([
  'model', 'messages', 'tools', 'stream', 'stream_options', 'system', 'metadata', 'input',
  'max_tokens', 'max_completion_tokens', 'reasoning', 'reasoning_effort', 'thinking',
  'enable_thinking', 'cache_control',
]);
const PARAM_KEY_RE = /^[a-zA-Z_][a-zA-Z0-9_]*$/;

type ParamValueType = 'string' | 'number' | 'string[]';

interface ParamRow {
  key: string;
  type: ParamValueType;
  stringValue: string;
  numberValue: string;
  arrayValues: string[];
}

function detectParamType(v: RequestParamValue): ParamValueType {
  if (Array.isArray(v)) return 'string[]';
  if (typeof v === 'number') return 'number';
  return 'string';
}

function buildParamRows(params?: Record<string, RequestParamValue>): ParamRow[] {
  const rows: ParamRow[] = [];
  const used = new Set<string>();
  for (const key of PREFILL_PARAM_KEYS) {
    const existing = params?.[key];
    used.add(key);
    if (existing === undefined) {
      rows.push({ key, type: 'number', stringValue: '', numberValue: '', arrayValues: [] });
      continue;
    }
    const type = detectParamType(existing);
    rows.push({
      key,
      type,
      stringValue: type === 'string' ? String(existing) : '',
      numberValue: type === 'number' ? String(existing) : '',
      arrayValues: type === 'string[]' ? [...(existing as string[])] : [],
    });
  }
  if (params) {
    for (const [key, value] of Object.entries(params)) {
      if (used.has(key)) continue;
      const type = detectParamType(value);
      rows.push({
        key,
        type,
        stringValue: type === 'string' ? String(value) : '',
        numberValue: type === 'number' ? String(value) : '',
        arrayValues: type === 'string[]' ? [...(value as string[])] : [],
      });
    }
  }
  return rows;
}

function emptyParamRow(): ParamRow {
  return { key: '', type: 'string', stringValue: '', numberValue: '', arrayValues: [] };
}

function ModelRow(props: { model: ModelInfo; onToggle: () => void; onRemove: () => void }) {
  const session = useSession();
  const [paramsOpen, setParamsOpen] = createSignal(false);
  const hasPrice = () => props.model.inputPricePerM > 0 || props.model.outputPricePerM > 0;
  const isUserDefault = () => props.model.id === session.selectedModel();
  const hasParams = () => Object.keys(props.model.requestParams || {}).length > 0;

  const handleSetDefault = async () => {
    if (isUserDefault()) return;
    if (!props.model.enabled) await session.toggleModel(props.model, true);
    await session.selectModel(props.model.id);
  };

  return (
    <>
      <div class={`group px-4 py-3 flex items-center gap-3 transition ${props.model.enabled ? '' : 'opacity-60'}`}>
        <div class="flex-1 min-w-0">
          <div class="flex items-center gap-2 flex-wrap">
            <span class="text-[13px] text-zinc-100 font-medium">{props.model.name}</span>
            <Show when={isUserDefault()}><Badge tone="blue">默认</Badge></Show>
            <Show when={props.model.isCustom}><Badge tone="violet">自定义</Badge></Show>
            <Show when={hasPrice()}><Badge tone="zinc">${fmtPrice(props.model.inputPricePerM)} / ${fmtPrice(props.model.outputPricePerM)}</Badge></Show>
          </div>
            <Show when={props.model.id !== props.model.name}>
            <div class="text-[11px] text-zinc-500 font-mono truncate mt-0.5">{props.model.id}</div>
          </Show>
          <Show when={props.model.contextWindowTokens}>
            <div class="text-[11px] text-zinc-500 mt-0.5">
              上下文 {props.model.contextWindowTokens!.toLocaleString()}
              <Show when={props.model.contextWindowSource}> · {props.model.contextWindowSource}</Show>
            </div>
          </Show>
        </div>
        <button
          type="button"
          onClick={() => setParamsOpen(true)}
          class={`relative h-8 px-2.5 rounded-md text-[11.5px] font-medium text-zinc-400 hover:text-[color:var(--accent)] hover:bg-[color:var(--accent-soft)] transition shrink-0 ${hasParams() ? 'opacity-100' : 'opacity-0 group-hover:opacity-100'}`}
          title="配置请求参数"
        >
          配置
          <Show when={hasParams()}>
            <span class="absolute top-1.5 right-1.5 w-1.5 h-1.5 rounded-full bg-[color:var(--accent)]" />
          </Show>
        </button>
        <Show when={props.model.enabled && !isUserDefault()}>
          <button type="button" onClick={handleSetDefault} class="h-8 px-2.5 rounded-md text-[11.5px] font-medium text-zinc-400 opacity-0 group-hover:opacity-100 hover:text-[color:var(--accent)] hover:bg-[color:var(--accent-soft)] transition shrink-0">
            设为默认
          </button>
        </Show>
        <Show when={props.model.isCustom}>
          <button type="button" onClick={props.onRemove} class="w-8 h-8 flex items-center justify-center rounded-md text-zinc-500 opacity-0 group-hover:opacity-100 hover:text-red-400 hover:bg-red-500/10 transition shrink-0" title="移除">
            <svg class="w-4 h-4" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="1.8"><path stroke-linecap="round" stroke-linejoin="round" d="M19 7l-.867 12.142A2 2 0 0116.138 21H7.862a2 2 0 01-1.995-1.858L5 7m5 4v6m4-6v6m1-10V4a1 1 0 00-1-1h-4a1 1 0 00-1 1v3M4 7h16" /></svg>
          </button>
        </Show>
        <Toggle on={props.model.enabled} onClick={props.onToggle} />
      </div>
      <Show when={paramsOpen()}>
        <ModelParamsModal
          model={props.model}
          onClose={() => setParamsOpen(false)}
          onSaved={async () => {
            await session.refreshModels();
            setParamsOpen(false);
          }}
        />
      </Show>
    </>
  );
}

function ModelParamsModal(props: {
  model: ModelInfo;
  onClose: () => void;
  onSaved: () => void | Promise<void>;
}) {
  const [rows, setRows] = createSignal<ParamRow[]>(buildParamRows(props.model.requestParams));
  const [error, setError] = createSignal('');
  const [saving, setSaving] = createSignal(false);
  const [contextWindow, setContextWindow] = createSignal(
    props.model.contextWindowSource === 'override' && props.model.contextWindowTokens
      ? String(props.model.contextWindowTokens)
      : '',
  );

  const updateRow = (idx: number, patch: Partial<ParamRow>) => {
    setRows((prev) => prev.map((r, i) => (i === idx ? { ...r, ...patch } : r)));
  };

  const changeType = (idx: number, type: ParamValueType) => {
    updateRow(idx, { type, stringValue: '', numberValue: '', arrayValues: type === 'string[]' ? [''] : [] });
  };

  const buildPayload = (): Record<string, RequestParamValue> | null => {
    setError('');
    const out: Record<string, RequestParamValue> = {};
    const seen = new Set<string>();
    for (const row of rows()) {
      const key = row.key.trim();
      const hasValue =
        row.type === 'string' ? row.stringValue.trim() !== ''
          : row.type === 'number' ? row.numberValue.trim() !== ''
            : row.arrayValues.some((v) => v.trim() !== '');
      if (!key && !hasValue) continue;
      if (!key) {
        setError('存在未填写 key 的字段');
        return null;
      }
      if (!PARAM_KEY_RE.test(key)) {
        setError(`无效的 key：${key}`);
        return null;
      }
      if (RESERVED_PARAM_KEYS.has(key)) {
        setError(`保留字段不可配置：${key}`);
        return null;
      }
      if (seen.has(key)) {
        setError(`重复的 key：${key}`);
        return null;
      }
      seen.add(key);
      if (!hasValue) continue;
      if (row.type === 'string') {
        out[key] = row.stringValue;
      } else if (row.type === 'number') {
        const raw = row.numberValue.trim();
        if (raw === '' || raw === '-' || raw === '.' || raw === '-.') {
          setError(`${key} 的数字无效`);
          return null;
        }
        const n = Number(raw);
        if (!Number.isFinite(n)) {
          setError(`${key} 的数字无效`);
          return null;
        }
        out[key] = n;
      } else {
        const arr = row.arrayValues.map((v) => v.trim()).filter(Boolean);
        if (arr.length === 0) continue;
        out[key] = arr;
      }
    }
    return out;
  };

  const handleSave = async () => {
    const payload = buildPayload();
    if (payload === null) return;
    setSaving(true);
    try {
      const rawWindow = contextWindow().trim();
      let contextWindowTokens: number | undefined;
      if (rawWindow === '') {
        contextWindowTokens = 0;
      } else {
        const n = Number(rawWindow);
        if (!Number.isFinite(n) || n < 0 || !Number.isInteger(n)) {
          setError('上下文窗口必须是非负整数（留空清除覆盖）');
          setSaving(false);
          return;
        }
        contextWindowTokens = n;
      }
      await setModelPreference({
        id: props.model.id,
        providerId: props.model.providerId,
        displayName: props.model.name,
        enabled: props.model.enabled,
        isCustom: props.model.isCustom,
        requestParams: payload,
        contextWindowTokens,
      });
      await props.onSaved();
    } catch (e: any) {
      setError(e?.message || '保存失败');
    } finally {
      setSaving(false);
    }
  };

  return (
    <div
      class="fixed inset-0 z-50 bg-black/60 backdrop-blur-[2px] flex items-center justify-center p-4"
      onClick={(e) => { if (e.target === e.currentTarget) props.onClose(); }}
    >
      <div class="w-full max-w-[720px] max-h-[min(90vh,720px)] bg-[color:var(--bg-surface)] border border-[color:var(--border-default)] rounded-2xl shadow-[0_24px_64px_rgba(0,0,0,0.6)] flex flex-col overflow-hidden">
        <div class="px-6 pt-6 pb-4 border-b border-[color:var(--border-subtle)] shrink-0">
          <div class="flex items-start justify-between gap-3">
            <div>
              <h2 class="text-[15px] font-semibold text-zinc-100">模型参数 · {props.model.name}</h2>
              <p class="text-[12px] text-zinc-500 mt-1 leading-relaxed">
                按提供商 API 线级字段名填写（如 top_p）。空行不会保存；清空全部并保存可恢复默认。
              </p>
            </div>
            <button type="button" onClick={props.onClose} class="w-8 h-8 flex items-center justify-center rounded-md text-zinc-500 hover:text-zinc-200 hover:bg-zinc-800 transition" aria-label="关闭">
              <svg class="w-4 h-4" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2"><path stroke-linecap="round" stroke-linejoin="round" d="M6 18L18 6M6 6l12 12" /></svg>
            </button>
          </div>
        </div>

        <div class="px-6 py-4 overflow-y-auto flex-1 min-h-0 space-y-3">
          <div class="rounded-lg border border-[color:var(--border-subtle)] bg-zinc-900/40 p-3 space-y-2">
            <div class="text-[12px] text-zinc-300 font-medium">上下文窗口</div>
            <div class="text-[11px] text-zinc-500">
              当前有效值：{props.model.contextWindowTokens?.toLocaleString?.() || props.model.contextWindowTokens || '未知'}
              <Show when={props.model.contextWindowSource}> · 来源 {props.model.contextWindowSource}</Show>
            </div>
            <input
              class="w-full h-9 px-2.5 rounded-md bg-zinc-900/60 border border-[color:var(--border-subtle)] text-[12px] text-zinc-100 font-mono outline-none focus:border-[color:var(--accent)]"
              value={contextWindow()}
              placeholder="可选覆盖，例如 64000 / 128000 / 256000 / 512000 / 1000000"
              onInput={(e) => setContextWindow(e.currentTarget.value)}
            />
          </div>
          <div class="grid grid-cols-[1fr_110px_1fr_36px] gap-2 text-[11px] text-zinc-500 font-medium px-1">
            <div>Key</div>
            <div>类型</div>
            <div>Value</div>
            <div />
          </div>
          <Index each={rows()}>
            {(row, idx) => (
              <div class="grid grid-cols-[1fr_110px_1fr_36px] gap-2 items-start">
                <input
                  class="h-9 px-2.5 rounded-md bg-zinc-900/60 border border-[color:var(--border-subtle)] text-[12px] text-zinc-100 font-mono outline-none focus:border-[color:var(--accent)]"
                  value={row().key}
                  placeholder="top_p"
                  onInput={(e) => updateRow(idx, { key: e.currentTarget.value })}
                />
                <select
                  class="h-9 px-2 rounded-md bg-zinc-900/60 border border-[color:var(--border-subtle)] text-[12px] text-zinc-200 outline-none focus:border-[color:var(--accent)]"
                  value={row().type}
                  onChange={(e) => changeType(idx, e.currentTarget.value as ParamValueType)}
                >
                  <option value="string">字符串</option>
                  <option value="number">数字</option>
                  <option value="string[]">字符串数组</option>
                </select>
                <div class="min-w-0">
                  <Show when={row().type === 'string'}>
                    <input
                      class="w-full h-9 px-2.5 rounded-md bg-zinc-900/60 border border-[color:var(--border-subtle)] text-[12px] text-zinc-100 outline-none focus:border-[color:var(--accent)]"
                      value={row().stringValue}
                      onInput={(e) => updateRow(idx, { stringValue: e.currentTarget.value })}
                    />
                  </Show>
                  <Show when={row().type === 'number'}>
                    <input
                      type="text"
                      inputMode="decimal"
                      placeholder="0.01"
                      class="w-full h-9 px-2.5 rounded-md bg-zinc-900/60 border border-[color:var(--border-subtle)] text-[12px] text-zinc-100 outline-none focus:border-[color:var(--accent)]"
                      value={row().numberValue}
                      onInput={(e) => {
                        const v = e.currentTarget.value.trimStart();
                        // Allow intermediate decimals while typing: "", "-", "0.", "0.01"
                        if (v === '' || /^-?\d*\.?\d*$/.test(v)) {
                          updateRow(idx, { numberValue: v });
                        }
                      }}
                    />
                  </Show>
                  <Show when={row().type === 'string[]'}>
                    <div class="space-y-1.5">
                      <Index each={row().arrayValues}>
                        {(item, j) => (
                          <div class="flex gap-1.5">
                            <input
                              class="flex-1 h-8 px-2.5 rounded-md bg-zinc-900/60 border border-[color:var(--border-subtle)] text-[12px] text-zinc-100 outline-none focus:border-[color:var(--accent)]"
                              value={item()}
                              onInput={(e) => {
                                const next = [...row().arrayValues];
                                next[j] = e.currentTarget.value;
                                updateRow(idx, { arrayValues: next });
                              }}
                            />
                            <button
                              type="button"
                              class="w-8 h-8 rounded-md text-zinc-500 hover:text-red-400 hover:bg-red-500/10"
                              onClick={() => {
                                const next = row().arrayValues.filter((_, k) => k !== j);
                                updateRow(idx, { arrayValues: next.length ? next : [''] });
                              }}
                            >
                              ×
                            </button>
                          </div>
                        )}
                      </Index>
                      <button
                        type="button"
                        class="text-[11px] text-[color:var(--accent)] hover:underline"
                        onClick={() => updateRow(idx, { arrayValues: [...row().arrayValues, ''] })}
                      >
                        + 添加 value
                      </button>
                    </div>
                  </Show>
                </div>
                <button
                  type="button"
                  class="w-9 h-9 flex items-center justify-center rounded-md text-zinc-500 hover:text-red-400 hover:bg-red-500/10"
                  onClick={() => setRows((prev) => prev.filter((_, i) => i !== idx))}
                  title="删除行"
                >
                  ×
                </button>
              </div>
            )}
          </Index>
          <button
            type="button"
            class="h-9 px-3 rounded-md text-[12px] font-medium text-zinc-300 border border-dashed border-zinc-600 hover:border-[color:var(--accent)] hover:text-[color:var(--accent)] transition"
            onClick={() => setRows((prev) => [...prev, emptyParamRow()])}
          >
            + 添加字段
          </button>
          <Show when={error()}>
            <div class="text-[12px] text-red-400">{error()}</div>
          </Show>
        </div>

        <div class="px-6 py-4 border-t border-[color:var(--border-subtle)] flex justify-end gap-2 shrink-0">
          <button type="button" onClick={props.onClose} class="h-9 px-3 rounded-md text-[12px] text-zinc-400 hover:text-zinc-200 hover:bg-zinc-800 transition">
            取消
          </button>
          <button
            type="button"
            disabled={saving()}
            onClick={handleSave}
            class="h-9 px-4 rounded-md text-[12px] font-medium text-white bg-[color:var(--accent)] hover:opacity-90 disabled:opacity-50 transition"
          >
            {saving() ? '保存中…' : '保存'}
          </button>
        </div>
      </div>
    </div>
  );
}

function fmtPrice(n: number): string {
  if (n === 0) return '0';
  if (n < 0.01) return n.toFixed(2);
  if (n < 1) return n.toFixed(2).replace(/0+$/, '').replace(/\.$/, '');
  if (Number.isInteger(n)) return String(n);
  return n.toFixed(2).replace(/0+$/, '').replace(/\.$/, '');
}

function Toggle(props: { on: boolean; onClick: () => void }) {
  return (
    <button type="button" onClick={props.onClick} role="switch" aria-checked={props.on}
      class={`group relative inline-flex items-center h-[22px] w-[38px] shrink-0 rounded-full transition-colors duration-200 ease-out focus:outline-none
        ${props.on ? 'bg-[color:var(--accent)]' : 'bg-zinc-700/60 hover:bg-zinc-600/70'}`}>
      <span class={`pointer-events-none inline-block h-[18px] w-[18px] rounded-full bg-white shadow transform transition-transform duration-200
        ${props.on ? 'translate-x-[18px]' : 'translate-x-[2px]'}`} />
    </button>
  );
}

function Badge(props: { tone: 'blue' | 'violet' | 'zinc'; children: any }) {
  const tones = {
    blue: 'text-[color:var(--accent)] bg-[color:var(--accent-soft)] ring-[color:var(--accent-ring)]',
    violet: 'text-violet-300 bg-violet-500/10 ring-violet-400/20',
    zinc: 'text-zinc-300 bg-zinc-500/10 ring-zinc-400/20',
  };
  return <span class={`text-[10px] font-medium px-1.5 py-0.5 rounded ring-1 ${tones[props.tone]}`}>{props.children}</span>;
}

function StatCell(props: { label: string; value: number | string; hint?: string }) {
  return (
    <div class="bg-[color:var(--bg-surface)] px-4 py-3.5">
      <div class="text-[10.5px] text-zinc-500 uppercase tracking-wider font-medium">{props.label}</div>
      <div class="mt-1 flex items-baseline gap-1.5">
        <div class="text-[20px] font-semibold text-zinc-100 tabular-nums leading-none">{props.value}</div>
        <Show when={props.hint}><div class="text-[11px] text-zinc-500">{props.hint}</div></Show>
      </div>
    </div>
  );
}

function FilterPill(props: { active: boolean; onClick: () => void; children: any }) {
  return (
    <button type="button" onClick={props.onClick}
      class={`h-7 px-3 text-[11.5px] font-medium rounded-md transition ${props.active ? 'bg-[color:var(--bg-elevated)] text-zinc-100 shadow-sm' : 'text-zinc-400 hover:text-zinc-200'}`}>
      {props.children}
    </button>
  );
}

function FormField(props: { label: string; required?: boolean; hint?: string; children: any }) {
  return (
    <label class="block">
      <div class="flex items-baseline justify-between mb-1.5">
        <span class="text-[11.5px] font-medium text-zinc-300">
          {props.label}
          <Show when={props.required}><span class="text-[color:var(--accent)] ml-0.5">*</span></Show>
        </span>
        <Show when={props.hint}><span class="text-[10.5px] text-zinc-500">{props.hint}</span></Show>
      </div>
      {props.children}
    </label>
  );
}
