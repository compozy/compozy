import type { QueryClient } from "@tanstack/react-query";

import type { SessionPayload } from "../types";
import { cancelSessionReads, patchCatalogRows, patchSessionReads } from "./session-catalog-patch";
import type { SettledSessionChange } from "./session-departure-settle";
import { cancelCatalogReads, rereadSessionMutationQueries } from "./session-query-invalidation";

/**
 * Shows a confirmed change of these sessions in every cached read, then rereads. It settles when the
 * cache shows the change. `reread` ends when each read on screen started after the change.
 */
export async function settleSessionChange(
  queryClient: QueryClient,
  { workspaceId, sessionIds, computerId }: SettledSessionChange,
  change: (session: SessionPayload) => SessionPayload
): Promise<{ reread: Promise<void> }> {
  const ids = new Set(sessionIds);
  await Promise.all([
    cancelCatalogReads(queryClient, workspaceId, computerId),
    cancelSessionReads(queryClient, computerId, ids),
  ]);
  const changed = (session: SessionPayload) => (ids.has(session.id) ? change(session) : session);
  patchCatalogRows(queryClient, computerId, changed);
  patchSessionReads(queryClient, computerId, changed);
  return {
    reread: rereadSessionMutationQueries(queryClient, workspaceId, sessionIds, computerId),
  };
}
