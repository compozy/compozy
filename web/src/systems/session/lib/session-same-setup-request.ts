import { createStoreLogic } from "@xstate/store";
import { useSelector } from "@xstate/store-react";

/**
 * The palette's "New session with same setup" acts on the focused session window. The palette names
 * the session; only the focused window that shows it listens, so one request starts one session.
 * The store holds which sessions have a listener, so the palette row follows registration.
 */
const sessionSameSetupLogic = createStoreLogic({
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

export const sessionSameSetupStore = sessionSameSetupLogic.createStore();

const listeners = new Map<string, () => void>();

export function requestSessionSameSetup(sessionId: string): void {
  listeners.get(sessionId)?.();
}

/** The focused window offers the verb for this session: the palette lists it only then. */
export function useSessionSameSetupOffered(sessionId: string | null): boolean {
  return useSelector(sessionSameSetupStore, state =>
    sessionId === null ? false : state.context.offered.includes(sessionId)
  );
}

/**
 * Subscribes the focused window's handler for its session; returns the unsubscribe. One handler per
 * session: a later subscriber replaces an earlier one, so a remount never starts two sessions.
 */
export function subscribeSessionSameSetup(sessionId: string, listener: () => void): () => void {
  listeners.set(sessionId, listener);
  sessionSameSetupStore.trigger.listened({ sessionId });
  return () => {
    if (listeners.get(sessionId) !== listener) return;
    listeners.delete(sessionId);
    sessionSameSetupStore.trigger.unlistened({ sessionId });
  };
}
