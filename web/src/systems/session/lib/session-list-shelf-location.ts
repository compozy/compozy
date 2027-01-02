import type { WorkspaceBadgeIdentity } from "@/systems/workspace";

import type { SessionPayload } from "../types";
import type { SessionListShelf } from "./session-list-shelf";

/** Every row a thread list renders: roots and their children. */
export function shelfLocationSessions(
  threads: readonly { session: SessionPayload; childSessions: readonly SessionPayload[] }[]
): SessionPayload[] {
  return threads.flatMap(thread => [thread.session, ...thread.childSessions]);
}

/** One computer's ungrouped body: a read-only or offline computer reads no folders. */
export function shelfLocationOfBody(body: {
  view: { shelf: SessionListShelf; badgeOf?: (session: SessionPayload) => WorkspaceBadgeIdentity };
  threads: Parameters<typeof shelfLocationSessions>[0];
  readOnly?: boolean;
}) {
  return {
    shelf: body.view.shelf,
    sessions: shelfLocationSessions(body.threads),
    badgeOf: body.view.badgeOf,
    readable: body.readOnly ? () => false : undefined,
  };
}
