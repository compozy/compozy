/**
 * The `session.panel.toggle` shortcut and palette command act on the focused session window only
 * (ADR-011 decision 7). The client op names that window; the window's panel host listens for its
 * own id.
 */
const listeners = new Map<string, Set<() => void>>();

export function requestSessionPanelToggle(windowId: string): void {
  for (const listener of listeners.get(windowId) ?? []) listener();
}

/** Subscribes one window's handler; returns the unsubscribe. */
export function subscribeSessionPanelToggle(windowId: string, listener: () => void): () => void {
  const set = listeners.get(windowId) ?? new Set<() => void>();
  set.add(listener);
  listeners.set(windowId, set);
  return () => {
    set.delete(listener);
    if (set.size === 0) listeners.delete(windowId);
  };
}
