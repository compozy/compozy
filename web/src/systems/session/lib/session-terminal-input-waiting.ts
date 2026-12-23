import { createStore } from "@xstate/store";

import { isRemoteComputerId } from "@/lib/computer-scope";

import type { SessionPayload } from "../types";
import { isNeedsYouBadge } from "./session-badge";
import { sessionComputerOf } from "./session-row-ref";

/**
 * The sessions of this computer whose terminal waits for the operator now. The bell is the only
 * read that covers every project and profile, so the shell publishes what the bell holds, and a
 * session row asks for its own id. It holds ids only. Transient, never persisted.
 */
export const sessionTerminalInputWaitingStore = createStore({
  context: { sessionIds: new Set<string>() as ReadonlySet<string> },
  on: {
    published: (context, event: { sessionIds: readonly string[] }) => {
      const same =
        event.sessionIds.length === context.sessionIds.size &&
        event.sessionIds.every(id => context.sessionIds.has(id));
      return same ? context : { sessionIds: new Set(event.sessionIds) };
    },
  },
});

/** Replaces the waiting sessions with these. Pass each id once. */
export function publishSessionTerminalInputWaiting(sessionIds: readonly string[]): void {
  sessionTerminalInputWaitingStore.trigger.published({ sessionIds });
}

/**
 * The session as its row shows it. The daemon's badge does not know of a terminal request, so an
 * open one lends the row the needs-you mark. A session that needs the operator already keeps its
 * own reason. For display only: actions take the session itself.
 */
export function withTerminalInputWaiting<T extends SessionPayload>(
  session: T,
  waiting: ReadonlySet<string>
): T {
  if (!waiting.has(session.id) || isRemoteComputerId(sessionComputerOf(session))) return session;
  if (isNeedsYouBadge(session.badge)) return session;
  return { ...session, badge: "waiting-for-input", board_column: "needs_you" };
}
