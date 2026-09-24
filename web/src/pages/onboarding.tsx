import { useNavigate } from '@solidjs/router';
import { For, Show, createSignal, createMemo } from 'solid-js';
import { useOnboarding } from '../context/onboarding';
import { useSession } from '../context/session';
import { setProviderConfig, validateProviderConfig, type ModelInfo } from '../api/client';
import { PROVIDER_DEFS, type ProviderDef } from '../lib/providers';

const OPENAI_COMPAT_DEFAULT_BASE_URL = 'https://api.openai.com/v1';

const KEY_HINTS: Record<string, string> = {
  anthropic: 'sk-ant-...',
  openai: 'sk-...',
  openrouter: 'sk-or-...',
  openai_compat: '部分本地端点可选',
};

// Onboarding wizard shown on first run when no LLM provider is configured.
// Step 1 pick provider → step 2 enter credentials → step 3 choose default model.
export default function Onboarding() {
  const onboarding = useOnboarding();
  const session = useSession();
  const navigate = useNavigate();

  const [step, setStep] = createSignal(1);
  const [providerId, setProviderId] = createSignal('');
  const [apiKey, setApiKey] = createSignal('');
  const [baseUrl, setBaseUrl] = createSignal('');
  const [saving, setSaving] = createSignal(false);
  const [error, setError] = createSignal('');
  const [selectedModelId, setSelectedModelId] = createSignal('');
  const [modelQuery, setModelQuery] = createSignal('');
  const [testing, setTesting] = createSignal(false);
  const [testResult, setTestResult] = createSignal<'idle' | 'ok' | 'fail'>('idle');
  const [testMessage, setTestMessage] = createSignal('');

  const def = createMemo<ProviderDef | undefined>(() =>
    PROVIDER_DEFS.find((p) => p.id === providerId()),
  );
  // A key field is always shown; it's just not required for openai_compat
  // (some local/self-hosted endpoints need none).
  const showKey = createMemo(() => true);
  const keyRequired = createMemo(() => providerId() !== 'openai_compat');
  const baseRequired = createMemo(() => providerId() === 'openai_compat' || def()?.openaiCompat === true);
  const providerModels = createMemo<ModelInfo[]>(() =>
    session.models().filter(
      (m) => m.providerId === providerId() && m.id !== '_configure' && m.providerAvailable !== false,
    ),
  );
  const filteredModels = createMemo<ModelInfo[]>(() => {
    const q = modelQuery().trim().toLowerCase();
    const models = providerModels();
    if (!q) return models;
    return models.filter(
      (m) => m.name.toLowerCase().includes(q) || m.id.toLowerCase().includes(q),
    );
  });

  const resetTest = () => {
    setTestResult('idle');
    setTestMessage('');
  };

  const pickProvider = (id: string) => {
    setProviderId(id);
    setError('');
    setApiKey('');
    setBaseUrl(id === 'openai_compat' ? OPENAI_COMPAT_DEFAULT_BASE_URL : '');
    setModelQuery('');
    resetTest();
    setStep(2);
  };

  const testKey = async () => {
    setError('');
    if (keyRequired() && !apiKey().trim()) {
      setError('请先输入 API key。');
      return;
    }
    setTesting(true);
    resetTest();
    try {
      const res = await validateProviderConfig(providerId(), {
        apiKey: apiKey().trim(),
        baseUrl: baseUrl().trim(),
      });
      if (res.ok) {
        setTestResult('ok');
      } else {
        setTestResult('fail');
        setTestMessage(res.error || '连接失败。');
      }
    } catch (e: any) {
      setTestResult('fail');
      setTestMessage(e?.message || '连接失败。');
    } finally {
      setTesting(false);
    }
  };

  const saveAndContinue = async () => {
    setError('');
    if (keyRequired() && !apiKey().trim()) {
      setError('请输入 API key。');
      return;
    }
    if (baseRequired() && !baseUrl().trim()) {
      setError('请输入 API base URL。');
      return;
    }
    setSaving(true);
    try {
      await setProviderConfig(providerId(), {
        apiKey: apiKey().trim(),
        baseUrl: baseUrl().trim(),
      });
      // The provider hot-reloads server-side on save, so the model list now
      // reflects the new credentials.
      await session.refreshModels();
      const models = providerModels();
      if (models.length === 0) {
        setError(
          '已保存，但未找到此提供商的模型。请检查 API key 或 base URL。',
        );
        return;
      }
      const preferred =
        models.find((m) => m.default && m.enabled) ||
        models.find((m) => m.enabled) ||
        models[0];
      setSelectedModelId(preferred.id);
      setStep(3);
    } catch (e: any) {
      setError(e?.message || '保存提供商配置失败。');
    } finally {
      setSaving(false);
    }
  };

  const finish = async () => {
    const modelId = selectedModelId();
    if (!modelId) {
      setError('请选择一个模型。');
      return;
    }
    // Make sure the chosen model is enabled so it shows up in the model picker.
    const model = providerModels().find((m) => m.id === modelId);
    if (model && !model.enabled) {
      try {
        await session.toggleModel(model, true);
      } catch {
        /* non-fatal */
      }
    }
    session.selectModel(modelId); // persists as the default (localStorage)
    await onboarding.refresh(); // clears needs-onboarding so the gate won't bounce
    navigate('/', { replace: true });
  };

  const skip = () => {
    onboarding.dismiss();
    navigate('/', { replace: true });
  };

  const back = () => {
    setError('');
    setStep((s) => Math.max(1, s - 1));
  };

  return (
    <div class="flex h-full min-h-0 w-full items-center justify-center bg-[color:var(--bg-base)] px-4 sm:px-6">
      <div class="w-full max-w-lg rounded-2xl border border-zinc-800 bg-[color:var(--bg-elevated,#18181b)] p-8 shadow-xl">
        {/* Header + step indicator */}
        <div class="mb-6 text-center">
          <h1 class="text-2xl font-semibold text-zinc-100">欢迎使用 MiniCode</h1>
          <p class="mt-2 text-sm text-zinc-400">
            连接 AI 提供商即可开始编码。大约需要一分钟。
          </p>
          <div class="mt-5 flex items-center justify-center gap-2">
            <For each={[1, 2, 3]}>
              {(n) => (
                <div
                  class={`h-1.5 rounded-full transition-all ${
                    step() === n ? 'w-8 bg-zinc-200' : 'w-4 bg-zinc-700'
                  }`}
                />
              )}
            </For>
          </div>
        </div>

        {/* Step 1 — pick provider */}
        <Show when={step() === 1}>
          <div class="grid grid-cols-2 gap-3">
            <For each={PROVIDER_DEFS}>
              {(p) => (
                <button
                  type="button"
                  onClick={() => pickProvider(p.id)}
                  class={`flex items-center gap-3 rounded-xl border border-zinc-800 ${p.bg} p-4 text-left ring-1 ${p.ring} transition hover:border-zinc-600`}
                >
                  <span class={`h-2.5 w-2.5 rounded-full ${p.dot}`} />
                  <span class="text-sm font-medium text-zinc-100">{p.label}</span>
                </button>
              )}
            </For>
          </div>
        </Show>

        {/* Step 2 — credentials */}
        <Show when={step() === 2}>
          <div class="space-y-4">
            <div class="flex items-center gap-2 text-sm text-zinc-300">
              <span class={`h-2.5 w-2.5 rounded-full ${def()?.dot}`} />
              <span class="font-medium">{def()?.label}</span>
            </div>

            <Show when={showKey()}>
              <label class="block">
                <span class="mb-1.5 block text-xs font-medium text-zinc-400">
                  API key{keyRequired() ? '' : '（可选）'}
                </span>
                <input
                  type="password"
                  autocomplete="off"
                  value={apiKey()}
                  onInput={(e) => {
                    setApiKey(e.currentTarget.value);
                    resetTest();
                  }}
                  placeholder={KEY_HINTS[providerId()] || ''}
                  class="w-full rounded-lg border border-zinc-700 bg-zinc-900 px-3 py-2 text-sm text-zinc-100 outline-none focus:border-zinc-500"
                />
              </label>
            </Show>

            <Show when={def()?.hasBaseURL}>
              <label class="block">
                <span class="mb-1.5 block text-xs font-medium text-zinc-400">
                  Base URL（可选）
                </span>
                <input
                  type="text"
                  autocomplete="off"
                  value={baseUrl()}
                  onInput={(e) => {
                    setBaseUrl(e.currentTarget.value);
                    resetTest();
                  }}
                  placeholder="https://..."
                  class="w-full rounded-lg border border-zinc-700 bg-zinc-900 px-3 py-2 text-sm text-zinc-100 outline-none focus:border-zinc-500"
                />
              </label>
            </Show>

            <div class="flex items-center gap-3">
              <button
                type="button"
                onClick={testKey}
                disabled={testing()}
                class="rounded-lg border border-zinc-700 px-3 py-1.5 text-xs font-medium text-zinc-300 transition hover:border-zinc-500 hover:text-zinc-100 disabled:opacity-50"
              >
                {testing() ? '测试中…' : '测试连接'}
              </button>
              <Show when={testResult() === 'ok'}>
                <span class="text-xs text-emerald-400">✓ 已连接</span>
              </Show>
              <Show when={testResult() === 'fail'}>
                <span class="truncate text-xs text-red-400" title={testMessage()}>
                  ✗ {testMessage()}
                </span>
              </Show>
            </div>
          </div>
        </Show>

        {/* Step 3 — choose default model */}
        <Show when={step() === 3}>
          <div class="space-y-3">
            <p class="text-sm text-zinc-400">选择默认模型：</p>
            <input
              type="text"
              autocomplete="off"
              value={modelQuery()}
              onInput={(e) => setModelQuery(e.currentTarget.value)}
              placeholder="搜索模型…"
              class="w-full rounded-lg border border-zinc-700 bg-zinc-900 px-3 py-2 text-sm text-zinc-100 outline-none focus:border-zinc-500"
            />
            <div class="max-h-64 space-y-1.5 overflow-y-auto pr-1">
              <For each={filteredModels()}>
                {(m) => (
                  <button
                    type="button"
                    onClick={() => setSelectedModelId(m.id)}
                    class={`flex w-full items-center justify-between rounded-lg border px-3 py-2.5 text-left transition ${
                      selectedModelId() === m.id
                        ? 'border-zinc-400 bg-zinc-800/60'
                        : 'border-zinc-800 hover:border-zinc-600'
                    }`}
                  >
                    <span class="min-w-0">
                      <span class="block truncate text-sm text-zinc-100">{m.name}</span>
                      <span class="block truncate text-xs text-zinc-500">{m.id}</span>
                    </span>
                    <Show when={selectedModelId() === m.id}>
                      <span class="ml-3 shrink-0 text-xs text-zinc-300">✓</span>
                    </Show>
                  </button>
                )}
              </For>
              <Show when={filteredModels().length === 0}>
                <p class="px-1 py-6 text-center text-xs text-zinc-500">
                  没有匹配「{modelQuery()}」的模型。
                </p>
              </Show>
            </div>
          </div>
        </Show>

        {/* Error */}
        <Show when={error()}>
          <p class="mt-4 rounded-lg border border-red-900/50 bg-red-950/40 px-3 py-2 text-xs text-red-300">
            {error()}
          </p>
        </Show>

        {/* Footer actions */}
        <div class="mt-7 flex items-center justify-between">
          <Show
            when={step() > 1}
            fallback={
              <button
                type="button"
                onClick={skip}
                class="text-xs text-zinc-500 underline underline-offset-4 hover:text-zinc-300"
              >
                暂时跳过
              </button>
            }
          >
            <button
              type="button"
              onClick={back}
              class="text-sm text-zinc-400 hover:text-zinc-200"
            >
              ← 返回
            </button>
          </Show>

          <Show when={step() === 2}>
            <button
              type="button"
              onClick={saveAndContinue}
              disabled={saving()}
              class="rounded-lg bg-zinc-100 px-4 py-2 text-sm font-medium text-zinc-900 transition hover:bg-white disabled:opacity-50"
            >
              {saving() ? '保存中…' : '继续'}
            </button>
          </Show>

          <Show when={step() === 3}>
            <button
              type="button"
              onClick={finish}
              class="rounded-lg bg-zinc-100 px-4 py-2 text-sm font-medium text-zinc-900 transition hover:bg-white"
            >
              开始编码
            </button>
          </Show>
        </div>
      </div>
    </div>
  );
}
