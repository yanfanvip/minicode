import { presetById } from './provider-presets';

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
  { id: 'openai_compat', label: 'OpenAI 兼容',  dot: 'bg-amber-400',   bg: 'bg-amber-500/10',   ring: 'ring-amber-400/20',  hasBaseURL: true,  supportsEmbed: true, openaiCompat: true },
];

export function providerDefFromConfig(cfg: {
  providerId: string;
  displayName?: string;
  openaiCompat?: boolean;
  isCustom?: boolean;
  providerType?: string;
}): ProviderDef {
  const builtin = PROVIDER_DEFS.find((p) => p.id === cfg.providerId);
  if (builtin) return builtin;

  const pt = cfg.providerType || '';
  const preset = presetById(pt);
  const isOllama = pt === 'ollama';
  const isAnthropic = pt === 'anthropic' || pt === 'anthropic_compat';

  let label = cfg.displayName || cfg.providerId.replace(/^custom\//, '');
  if (preset) label = preset.label;
  else if (pt === 'openai_compat') label = cfg.displayName || label;

  return {
    id: cfg.providerId,
    label,
    dot: isOllama ? 'bg-sky-400' : isAnthropic ? 'bg-orange-400' : preset ? 'bg-violet-400' : 'bg-amber-400',
    bg: isOllama ? 'bg-sky-500/10' : isAnthropic ? 'bg-orange-500/10' : preset ? 'bg-violet-500/10' : 'bg-amber-500/10',
    ring: isOllama ? 'ring-sky-400/20' : isAnthropic ? 'ring-orange-400/20' : preset ? 'ring-violet-400/20' : 'ring-amber-400/20',
    hasBaseURL: true,
    supportsEmbed: cfg.openaiCompat ?? cfg.isCustom ?? cfg.providerId.startsWith('custom/'),
    openaiCompat: !isAnthropic && !isOllama,
    isCustom: cfg.isCustom ?? cfg.providerId.startsWith('custom/'),
  };
}

export function providerDefsFromConfigs(configs: Array<{
  providerId: string;
  displayName?: string;
  openaiCompat?: boolean;
  isCustom?: boolean;
  providerType?: string;
}>): ProviderDef[] {
  return configs.map((c) => providerDefFromConfig(c));
}

export const LOCAL_EMBED_PROVIDER = {
  id: 'local',
  label: '内置（无需配置）',
  dot: 'bg-zinc-300',
  bg: 'bg-zinc-400/10',
  ring: 'ring-zinc-300/20',
  hasBaseURL: false,
  supportsEmbed: true,
};

export const EMBED_PROVIDERS = [LOCAL_EMBED_PROVIDER, ...PROVIDER_DEFS.filter((p) => p.supportsEmbed)];

export const CHAT_PROVIDERS = [
  { id: '', label: '使用默认（主 LLM）' },
  ...PROVIDER_DEFS.map((p) => ({ id: p.id, label: p.label })),
];
