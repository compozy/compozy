import type { QueryClient } from "@tanstack/react-query";

import type { SessionStopResult } from "../types";
import { cachedCatalogRows, cachedFamilyIds } from "./session-catalog-patch";
import { settleSessionChange } from "./session-change-settle";
import type { SettledSessionChange } from "./session-departure-settle";

/**
 * Shows the state that the daemon answered to a stop, then rereads. Without it, a list that takes
 * seconds to read offers Stop again for a session that already stops. A stop with children shows
 * the same state on each child that still ran.
 */
export async function settleStoppedSession(
  queryClient: QueryClient,
  { sessionIds, ...owner }: SettledSessionChange,
  { state }: SessionStopResult,
  includeChildren = false
): Promise<void> {
  const roots = new Set(sessionIds);
  const ids = new Set(sessionIds);
  if (includeChildren) {
    const rows = cachedCatalogRows(queryClient, owner.computerId);
    for (const root of roots) for (const id of cachedFamilyIds(rows, root)) ids.add(id);
  }
  await settleSessionChange(queryClient, { ...owner, sessionIds: [...ids] }, session => {
    if (session.state === state) return session;
    if (session.state === "stopped" && !roots.has(session.id)) return session;
    return { ...session, state };
  });
}
