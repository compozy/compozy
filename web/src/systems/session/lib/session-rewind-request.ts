import { createStoreLogic } from "@xstate/store";

/**
 * Command palette & shortcut routing for `session.rewind` ("Rewind to checkpoint…").
 * Mirrors `session-same-setup-request.ts` (session-scoped palette eligibility) and
 * `session-side-toggle-request.ts` (focused window-scoped client op dispatch).
 */
const sessionRewindOfferLogic = createStoreLogic({
  context: (): { offered: readonly string[] } => ({ offered: [] }),
  on: {
    listened: (context, event: { sessionId: string }) =>
      context.offered.includes(event.sessionId)
        ? context
        : { offered: [...context.offered, event.sessionId] },
    unlistened: (context, event: { sessionId: string }) => ({
      offered: context.offered.filter(id => id !== event.sessionId),
    }),
  },
});

export const sessionRewindOfferStore = sessionRewindOfferLogic.createStore();

const sessionListeners = new Map<string, () => void>();
const windowListeners = new Map<string, Set<() => void>>();

/** Opens the checkpoint picker for one focused rewind-eligible session from the palette. */
export function requestSessionRewindPicker(sessionId: string): void {
  sessionListeners.get(sessionId)?.();
}

/** Subscribes the focused window's session to palette `session.rewind` requests. */
export function subscribeSessionRewindPicker(
  sessionId: string,
  listener: () => void
): () => void {
  sessionListeners.set(sessionId, listener);
  sessionRewindOfferStore.trigger.listened({ sessionId });
  return () => {
    if (sessionListeners.get(sessionId) !== listener) return;
    sessionListeners.delete(sessionId);
    sessionRewindOfferStore.trigger.unlistened({ sessionId });
  };
}

/** Opens the checkpoint picker for the focused session window (`session.rewind` client op). */
export function requestWindowSessionRewindPicker(windowId: string): void {
  for (const listener of windowListeners.get(windowId) ?? []) listener();
}

/** Subscribes one session window to `session.rewind` client-op invocations. */
export function subscribeWindowSessionRewindPicker(
  windowId: string,
  listener: () => void
): () => void {
  const set = windowListeners.get(windowId) ?? new Set<() => void>();
  set.add(listener);
  windowListeners.set(windowId, set);
  return () => {
    set.delete(listener);
    if (set.size === 0) windowListeners.delete(windowId);
  };
}
