import { createStoreLogic } from "@xstate/store";

import type { SessionSideDraft } from "../contexts/session-side-panel-state";

interface SessionSideKeptDraftsState {
  /** By session row key, oldest first. */
  drafts: Readonly<Record<string, readonly SessionSideDraft[]>>;
}

type SessionSideKeptDraftsEvents = {
  kept: { sessionKey: string; draft: SessionSideDraft };
  taken: { sessionKey: string };
};

const sessionSideKeptDraftsLogic = createStoreLogic<
  SessionSideKeptDraftsState,
  SessionSideKeptDraftsEvents
>({
  context: { drafts: {} },
  on: {
    kept: ({ drafts }, { sessionKey, draft }) => ({
      drafts: { ...drafts, [sessionKey]: [...(drafts[sessionKey] ?? []), draft] },
    }),
    taken: ({ drafts }, { sessionKey }) => {
      if (!drafts[sessionKey]) return undefined;
      const { [sessionKey]: _taken, ...rest } = drafts;
      return { drafts: rest };
    },
  },
});

/**
 * One store for the whole app. A session window owns its side chat drafts, but the open request of
 * a draft can fail after that window closed. The draft waits here for a window of the same session.
 */
export const sessionSideKeptDraftsStore = sessionSideKeptDraftsLogic.createStore();

/**
 * Keeps the complete draft: a failed question holds the request and the key that Retry sends again.
 * A file still uploading reports to the closed window, so the draft shows it as failed.
 */
export function keepSideDraft(sessionKey: string, draft: SessionSideDraft): void {
  const attachments = draft.attachments.map(item =>
    item.state === "uploading" ? { ...item, state: "error" as const } : item
  );
  sessionSideKeptDraftsStore.trigger.kept({ sessionKey, draft: { ...draft, attachments } });
}

/** Hands the waiting drafts to one window. A second window of the session gets none. */
export function takeKeptSideDrafts(sessionKey: string): readonly SessionSideDraft[] {
  const waiting = sessionSideKeptDraftsStore.getSnapshot().context.drafts[sessionKey] ?? [];
  sessionSideKeptDraftsStore.trigger.taken({ sessionKey });
  return waiting;
}
