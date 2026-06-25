export interface ProviderDef {
  id: string;
  label: string;
  dot: string;
  bg: string;
  ring: string;
  hasBaseURL: boolean;
  supportsEmbed: boolean;
  openaiCompat?: boolean;
  isCustom?: boolean;
}

export const PROVIDER_DEFS: ProviderDef[] = [
  { id: 'anthropic',     label: 'Anthropic',          dot: 'bg-orange-400',  bg: 'bg-orange-500/10',  ring: 'ring-orange-400/20', hasBaseURL: false, supportsEmbed: false },
  { id: 'openai',        label: 'OpenAI',             dot: 'bg-emerald-400', bg: 'bg-emerald-500/10', ring: 'ring-emerald-400/20', hasBaseURL: true,  supportsEmbed: true  },
  { id: 'openrouter',    label: 'OpenRouter',         dot: 'bg-violet-400',  bg: 'bg-violet-500/10',  ring: 'ring-violet-400/20', hasBaseURL: false, supportsEmbed: true  },
  { id: 'ollama',        label: 'Ollama',             dot: 'bg-sky-400',     bg: 'bg-sky-500/10',     ring: 'ring-sky-400/20',    hasBaseURL: true,  supportsEmbed: true  },
  { id: 'openai_compat', label: 'OpenAI Compatible',  dot: 'bg-amber-400',   bg: 'bg-amber-500/10',   ring: 'ring-amber-400/20',  hasBaseURL: true,  supportsEmbed: false, openaiCompat: true },
];

export function providerDefFromConfig(cfg: {
  providerId: string;
  displayName?: string;
  openaiCompat?: boolean;
  isCustom?: boolean;
}): ProviderDef {
  const builtin = PROVIDER_DEFS.find((p) => p.id === cfg.providerId);
  if (builtin) return builtin;
  return {
    id: cfg.providerId,
    label: cfg.displayName || cfg.providerId.replace(/^custom\//, ''),
    dot: 'bg-amber-400',
    bg: 'bg-amber-500/10',
    ring: 'ring-amber-400/20',
    hasBaseURL: true,
    supportsEmbed: false,
    openaiCompat: cfg.openaiCompat ?? cfg.isCustom ?? cfg.providerId.startsWith('custom/'),
    isCustom: cfg.isCustom ?? cfg.providerId.startsWith('custom/'),
  };
}

export function providerDefsFromConfigs(configs: Array<{
  providerId: string;
  displayName?: string;
  openaiCompat?: boolean;
  isCustom?: boolean;
}>): ProviderDef[] {
  return configs.map((c) => providerDefFromConfig(c));
}

// Inbuilt embedder — runs a sentence model inside the ogcode binary. No API
// key, base URL, or model selection required; always available.
export const LOCAL_EMBED_PROVIDER = {
  id: 'local',
  label: 'Built-in (no setup)',
  dot: 'bg-zinc-300',
  bg: 'bg-zinc-400/10',
  ring: 'ring-zinc-300/20',
  hasBaseURL: false,
  supportsEmbed: true,
};

// Embed providers shown in the settings UI, with the built-in option first so
// agentic memory works out of the box with zero configuration.
export const EMBED_PROVIDERS = [LOCAL_EMBED_PROVIDER, ...PROVIDER_DEFS.filter((p) => p.supportsEmbed)];

export const CHAT_PROVIDERS = [
  { id: '', label: 'Use default (your main LLM)' },
  ...PROVIDER_DEFS.map((p) => ({ id: p.id, label: p.label })),
];
