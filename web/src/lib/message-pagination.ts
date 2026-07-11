import type { MessageWithParts } from '../api/client';

export const MESSAGE_PAGE_SIZE = 50;

export function filterSessionMessages(
  msgs: MessageWithParts[],
  sessionId: string,
): MessageWithParts[] {
  return msgs.filter(
    (m) => m.info.sessionId === sessionId && !m.info.id.startsWith('temp-'),
  );
}

export function oldestMessageId(
  msgs: MessageWithParts[],
  sessionId: string,
): string | undefined {
  return filterSessionMessages(msgs, sessionId)[0]?.info.id;
}

export function newestMessageId(
  msgs: MessageWithParts[],
  sessionId: string,
): string | undefined {
  const filtered = filterSessionMessages(msgs, sessionId);
  return filtered[filtered.length - 1]?.info.id;
}
