import type { QueryClient } from "@tanstack/react-query";

import type { SessionPayload, SessionStopResult } from "../types";
import { patchCatalogRows, patchSessionReads } from "./session-catalog-patch";
import type { SettledSessionChange } from "./session-departure-settle";
import { cancelCatalogReads, rereadSessionMutationQueries } from "./session-query-invalidation";

/**
 * Shows the state that the daemon answered to a stop, then rereads. Without it, a list that takes
 * seconds to read offers Stop again for a session that already stops.
 */
export async function settleStoppedSession(
  queryClient: QueryClient,
  { workspaceId, sessionIds, computerId }: SettledSessionChange,
  { state }: SessionStopResult
): Promise<void> {
  await cancelCatalogReads(queryClient, workspaceId, computerId);
  const ids = new Set(sessionIds);
  const change = (session: SessionPayload): SessionPayload =>
    ids.has(session.id) && session.state !== state ? { ...session, state } : session;
  patchCatalogRows(queryClient, computerId, change);
  patchSessionReads(queryClient, computerId, change);
  void rereadSessionMutationQueries(queryClient, workspaceId, sessionIds, computerId);
}
