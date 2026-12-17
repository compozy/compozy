/**
 * Lightweight session-scoped pub/sub notified immediately when a direct checkpoint rewind
 * commits, so active inline Edit message mode exits cleanly without touching any unrelated
 * unsent composer draft (`US-007.EC-1`).
 */
const listeners = new Map<string, Set<() => void>>();

export function notifySessionRewindCommitted(sessionId: string): void {
  for (const listener of listeners.get(sessionId) ?? []) listener();
}

export function subscribeSessionRewindCommitted(
  sessionId: string,
  listener: () => void
): () => void {
  const set = listeners.get(sessionId) ?? new Set<() => void>();
  set.add(listener);
  listeners.set(sessionId, set);
  return () => {
    set.delete(listener);
    if (set.size === 0) listeners.delete(sessionId);
  };
}
