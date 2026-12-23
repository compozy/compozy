import { createStore } from "@xstate/store";

interface FilesWindowOpenersContext {
  /** Files window id → the session that opened a file in it last. */
  openers: Readonly<Record<string, string>>;
}

/**
 * Which session opened each Files window. Nothing else in the shell keeps it: a focus order knows
 * the last used windows, not the one a file came from. It lasts as long as the page.
 */
export const filesWindowOpenersStore = createStore({
  context: { openers: {} } as FilesWindowOpenersContext,
  on: {
    /** `live` are the open windows, so the record of a closed one goes away. */
    openedBySession: (
      { openers },
      event: { windowId: string; sessionId: string; live: readonly string[] }
    ) => {
      const live = new Set(event.live);
      return {
        openers: {
          ...Object.fromEntries(Object.entries(openers).filter(([id]) => live.has(id))),
          [event.windowId]: event.sessionId,
        },
      };
    },
  },
});

export function filesWindowOpener(windowId: string): string | null {
  return filesWindowOpenersStore.getSnapshot().context.openers[windowId] ?? null;
}
