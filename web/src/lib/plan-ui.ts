import type { MessageWithParts } from '../api/client';

export type PlanUiMode = 'chat' | 'document' | 'executing';

const PLAN_PLACEHOLDER = /Planning in progress — no draft yet/i;

function planBody(content: string): string {
  return content.replace(/\n## Tasks[\s\S]*$/, '').trim();
}

function textPartContent(part: { type: string; data: unknown }): string {
  if (part.type !== 'text') return '';
  try {
    const raw = part.data;
    const parsed = typeof raw === 'string' ? JSON.parse(raw) : raw;
    if (parsed && typeof parsed === 'object' && 'text' in parsed) {
      return String((parsed as { text: string }).text || '');
    }
  } catch {
    /* ignore */
  }
  return '';
}

/** Last assistant text from plan session messages (legacy fallback). */
export function lastAssistantPlanText(messages: MessageWithParts[], sessionId?: string): string {
  for (let i = messages.length - 1; i >= 0; i--) {
    const msg = messages[i];
    if (sessionId && msg.info.sessionId !== sessionId) continue;
    if (msg.info.role !== 'assistant') continue;
    const chunks = (msg.parts || [])
      .map(textPartContent)
      .filter((t) => t.trim().length > 0);
    if (chunks.length > 0) return chunks.join('\n\n');
  }
  return '';
}

/** Whether synced plan document has real content (not the placeholder). */
export function hasPlanDocumentContent(content: string | undefined | null): boolean {
  if (!content?.trim()) return false;
  if (PLAN_PLACEHOLDER.test(content)) return false;
  return planBody(content).length > 0;
}

export function planUiMode(params: {
  locked: boolean;
  hasDraft?: boolean;
  documentContent: string | undefined | null;
  /** Agent loop still running — full chat when no draft yet. */
  planning?: boolean;
}): PlanUiMode {
  if (params.locked) return 'executing';
  if (params.hasDraft || hasPlanDocumentContent(params.documentContent)) return 'document';
  if (params.planning) return 'chat';
  return 'chat';
}
