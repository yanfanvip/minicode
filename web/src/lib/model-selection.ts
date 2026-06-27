import type { ModelInfo } from '../api/client';

export const MODEL_STORAGE_KEY = 'minicode-selected-model';

/** User's persisted default (localStorage). Not the in-flight session override. */
export function readStoredModelId(): string {
  if (typeof localStorage === 'undefined') return '';
  try {
    return localStorage.getItem(MODEL_STORAGE_KEY) || '';
  } catch {
    return '';
  }
}

export function writeStoredModelId(modelId: string): void {
  if (typeof localStorage === 'undefined') return;
  try {
    if (modelId) localStorage.setItem(MODEL_STORAGE_KEY, modelId);
  } catch {
    /* ignore quota errors */
  }
}

export function defaultModelId(models: ModelInfo[]): string {
  const enabled = models.filter((m) => m.enabled);
  const defaults = enabled.filter((m) => m.default);
  if (defaults.length > 0) return defaults[0].id;
  if (enabled.length > 0) return enabled[0].id;
  return '';
}

function isEnabledModelId(models: ModelInfo[], id: string): boolean {
  return !!id && models.some((m) => m.id === id && m.enabled);
}

export interface ResolveModelOptions {
  models: ModelInfo[];
  /** In-memory override while the user changes model (cleared on entity switch). */
  pendingModel?: string;
  /** Model persisted on the active session / plan. */
  entityModel?: string;
  /** Fallback from localStorage when no entity is bound. */
  storedModel?: string;
}

/**
 * Resolve the model id shown in the selector and sent with prompts.
 * Priority: pending override → entity → stored preference → catalog default.
 */
export function resolveSelectedModelId(opts: ResolveModelOptions): string {
  const {
    models,
    pendingModel = '',
    entityModel = '',
    storedModel = '',
  } = opts;

  const catalogReady = models.length > 0;
  const candidates = [pendingModel, entityModel, storedModel];

  for (const id of candidates) {
    if (!id) continue;
    if (!catalogReady || isEnabledModelId(models, id)) return id;
  }

  if (catalogReady) return defaultModelId(models);

  for (const id of candidates) {
    if (id) return id;
  }
  return '';
}
