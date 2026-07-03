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

/** Infer whether older messages may exist after a latest-page fetch. */
export function hasMoreFromLatestFetch(
  prev: MessageWithParts[],
  incoming: MessageWithParts[],
  sessionId: string,
): boolean {
  if (incoming.length < MESSAGE_PAGE_SIZE) return false;
  const prevFiltered = filterSessionMessages(prev, sessionId);
  if (prevFiltered.length === 0) return true;
  const oldestLoaded = prevFiltered[0].info.id;
  const oldestIncoming = incoming[0]?.info.id;
  if (oldestIncoming && oldestLoaded < oldestIncoming) {
    return false;
  }
  return true;
}
