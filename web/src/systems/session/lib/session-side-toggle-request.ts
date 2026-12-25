/**
 * The `session.side.toggle` shortcut and palette command act on the focused session window only
 * (UT-054). The client op names that window; the window's side chat host listens for its own id.
 */
const listeners = new Map<string, Set<() => void>>();
const newSideChatListeners = new Map<string, Set<() => void>>();
const pendingNewSideChat = new Set<string>();

export function requestSessionSideToggle(windowId: string): void {
  for (const listener of listeners.get(windowId) ?? []) listener();
}

/** Subscribes one window's handler; returns the unsubscribe. */
export function subscribeSessionSideToggle(windowId: string, listener: () => void): () => void {
  const set = listeners.get(windowId) ?? new Set<() => void>();
  set.add(listener);
  listeners.set(windowId, set);
  return () => {
    set.delete(listener);
    if (set.size === 0) listeners.delete(windowId);
  };
}

/** Opens the "New side chat" panel inside a session when triggered from a list row or board card. */
export function requestSessionNewSideChat(sessionId: string): void {
  if (!sessionId) return;
  const active = newSideChatListeners.get(sessionId);
  if (active && active.size > 0) {
    for (const listener of active) listener();
    return;
  }
  pendingNewSideChat.add(sessionId);
}

/** Subscribes a mounted session window to "New side chat" requests for `sessionId`. */
export function subscribeSessionNewSideChat(sessionId: string, listener: () => void): () => void {
  const set = newSideChatListeners.get(sessionId) ?? new Set<() => void>();
  set.add(listener);
  newSideChatListeners.set(sessionId, set);
  if (pendingNewSideChat.delete(sessionId)) listener();
  return () => {
    set.delete(listener);
    if (set.size === 0) newSideChatListeners.delete(sessionId);
  };
}
