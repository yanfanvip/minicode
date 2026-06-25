import type { ModelInfo } from '../api/client';

/** Models that can actually be invoked (provider configured, not a placeholder). */
export function isSelectableModel(m: ModelInfo): boolean {
  if (m.id === '_configure') return false;
  return m.providerAvailable !== false;
}

/** Models available for build flows (call graph, doc index) — any configured provider. */
export function selectableModels(models: ModelInfo[]): ModelInfo[] {
  return models.filter(isSelectableModel);
}

/** Models shown in the main chat model picker — must also be enabled in Settings. */
export function enabledSelectableModels(models: ModelInfo[]): ModelInfo[] {
  return models.filter((m) => m.enabled && isSelectableModel(m));
}

export function defaultSelectableModel(models: ModelInfo[]): ModelInfo | undefined {
  const list = selectableModels(models);
  return list.find((m) => m.default) || list[0];
}

export const PROVIDER_LABELS: Record<string, string> = {
  anthropic: 'Anthropic',
  openai: 'OpenAI',
  openrouter: 'OpenRouter',
  ollama: 'Ollama',
  openai_compat: 'OpenAI Compatible',
  google: 'Google',
  mistral: 'Mistral',
};

export const PROVIDER_COLORS: Record<string, string> = {
  anthropic: '#fb923c',
  openai: '#34d399',
  openrouter: '#a78bfa',
  ollama: '#14b8a6',
  openai_compat: '#fbbf24',
  google: '#60a5fa',
  mistral: '#f43f5e',
};

export function providerLabel(id: string): string {
  if (PROVIDER_LABELS[id]) return PROVIDER_LABELS[id];
  if (id.startsWith('custom/')) return id.slice('custom/'.length);
  return id;
}

export function providerColor(id: string): string {
  return PROVIDER_COLORS[id] || '#71717a';
}
