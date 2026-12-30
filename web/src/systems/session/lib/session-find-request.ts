import { createStore } from "@xstate/store";

import type { ComputerId } from "@/lib/computer-scope";
import { sessionRowKey } from "./session-row-ref";
import { takeSessionFindTarget, type SessionFindTarget } from "./session-deeplink-search";

export interface SessionFindRequest extends SessionFindTarget {
  readonly key: number;
  /** The session and its computer (`sessionRowKey`). */
  readonly session: string;
  /** `searching`: the conversation opened Find and waits for the answer to the text. */
  readonly phase: "requested" | "searching";
}

/**
 * One pending "open at the message", kept while the window of its session mounts. Only this page
 * holds it: the text of a search never goes to a saved window layout.
 */
export const sessionFindRequestStore = createStore({
  context: { key: 0, request: null as SessionFindRequest | null },
  on: {
    requested: (context, event: SessionFindTarget & { session: string }) => {
      const key = context.key + 1;
      const { session, text, sequence, turnId } = event;
      return {
        key,
        request: { key, session, text, sequence, turnId, phase: "requested" as const },
      };
    },
    searching: (context, event: { key: number }) =>
      context.request?.key === event.key
        ? { ...context, request: { ...context.request, phase: "searching" as const } }
        : context,
    settled: (context, event: { key: number }) =>
      context.request?.key === event.key ? { ...context, request: null } : context,
  },
});

/** Asks the conversation of a session to open Find on a text, at one of its messages. */
export function requestSessionFind(
  session: { sessionId: string; computerId?: ComputerId },
  target: SessionFindTarget
): void {
  sessionFindRequestStore.trigger.requested({ session: sessionRowKey(session), ...target });
}

/**
 * Moves the one-time keys of a session route to a request. Returns the search that stays in the
 * route, or `null` when the route has nothing to read.
 */
export function consumeSessionFindSearch<T extends object>(
  search: T | undefined,
  session: { sessionId: string; computerId?: ComputerId }
): Omit<T, "find" | "at" | "turn"> | null {
  const taken = takeSessionFindTarget(search);
  if (taken === null) return null;
  if (taken.target !== null) requestSessionFind(session, taken.target);
  return taken.rest;
}
