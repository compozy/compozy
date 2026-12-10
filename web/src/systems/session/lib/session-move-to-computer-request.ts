import { createStoreLogic } from "@xstate/store";

/**
 * The palette's "Continue on another computer…" acts on the focused session window (`_uiux.md`
 * S1). Only the focused window that can start the move listens, so one request opens one dialog.
 * The store holds which sessions have a listener, so the palette row follows registration.
 */
const sessionMoveToComputerLogic = createStoreLogic({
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

export const sessionMoveToComputerStore = sessionMoveToComputerLogic.createStore();

const listeners = new Map<string, () => void>();

export function requestSessionMoveToComputer(sessionId: string): void {
  listeners.get(sessionId)?.();
}

/** One handler per session: a later subscriber replaces an earlier one. Returns the unsubscribe. */
export function subscribeSessionMoveToComputer(
  sessionId: string,
  listener: () => void
): () => void {
  listeners.set(sessionId, listener);
  sessionMoveToComputerStore.trigger.listened({ sessionId });
  return () => {
    if (listeners.get(sessionId) !== listener) return;
    listeners.delete(sessionId);
    sessionMoveToComputerStore.trigger.unlistened({ sessionId });
  };
}
