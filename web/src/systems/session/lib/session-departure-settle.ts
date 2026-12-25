import type { QueryClient } from "@tanstack/react-query";

import type { ComputerId } from "@/lib/computer-scope";

import {
  invalidateSessionMutationQueries,
  rereadSessionMutationQueries,
} from "./session-query-invalidation";

/** The sessions of one workspace that a single request changed. */
export interface SettledSessionChange {
  workspaceId: string;
  sessionIds: readonly string[];
  computerId?: ComputerId;
}

/**
 * Ends a departure with the daemon's answer. A failure puts the rows back at once. After a success
 * the rows wait for a reread that started after the change, so no row flashes back.
 */
export function settleSessionDeparture(
  queryClient: QueryClient,
  { workspaceId, sessionIds, computerId }: SettledSessionChange,
  error: unknown,
  release: (() => void) | undefined
): void {
  if (error) {
    release?.();
    for (const sessionId of sessionIds) {
      void invalidateSessionMutationQueries(queryClient, workspaceId, sessionId, computerId);
    }
    return;
  }
  void rereadSessionMutationQueries(queryClient, workspaceId, sessionIds, computerId).finally(() =>
    release?.()
  );
}
