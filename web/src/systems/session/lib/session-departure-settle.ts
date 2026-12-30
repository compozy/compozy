import type { QueryClient } from "@tanstack/react-query";

import type { ComputerId } from "@/lib/computer-scope";

import type { SessionPayload } from "../types";
import { sessionDeparturesStore, sessionIsLeaving } from "../stores/session-departures-store";
import { patchCatalogRows, patchSessionReads } from "./session-catalog-patch";
import {
  cancelCatalogReads,
  invalidateSessionMutationQueries,
  rereadCatalogsAfterDelete,
  rereadSessionMutationQueries,
} from "./session-query-invalidation";

/** The sessions of one workspace that a single request changed. */
export interface SettledSessionChange {
  workspaceId: string;
  sessionIds: readonly string[];
  computerId?: ComputerId;
}

interface SettledDeparture extends SettledSessionChange {
  /** The answer for a single session. An open window shows it before the reread ends. */
  confirmed?: SessionPayload;
}

/**
 * Ends a departure with the daemon's answer. A failure puts the rows back at once. After a success
 * the rows wait for a reread that started after the change, so no row flashes back.
 */
export function settleSessionDeparture(
  queryClient: QueryClient,
  { workspaceId, sessionIds, computerId, confirmed }: SettledDeparture,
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
  if (confirmed) {
    patchSessionReads(queryClient, computerId, session =>
      session.id === confirmed.id && session.archived_at !== confirmed.archived_at
        ? { ...session, archived_at: confirmed.archived_at }
        : session
    );
  }
  void rereadSessionMutationQueries(queryClient, workspaceId, sessionIds, computerId).finally(
    () => {
      dropDepartedRows(queryClient, sessionIds, computerId);
      release?.();
    }
  );
}

/**
 * The reread skips a catalog that no view shows, and one can fail. Such a catalog still has the row
 * as it was, and would show it again. An Undo already took its row out of the departures.
 */
function dropDepartedRows(
  queryClient: QueryClient,
  sessionIds: readonly string[],
  computerId?: ComputerId
): void {
  const ids = new Set(sessionIds);
  const { rows } = sessionDeparturesStore.getSnapshot().context;
  patchCatalogRows(queryClient, computerId, row =>
    ids.has(row.id) && sessionIsLeaving(rows, row) ? null : row
  );
}

/**
 * Takes deleted sessions out of every cached catalog. A delete has no Undo, so the rows go at once
 * and only a first load that started before the delete can still show them until its reread ends.
 */
export async function settleSessionDelete(
  queryClient: QueryClient,
  { workspaceId, sessionIds, computerId }: SettledSessionChange,
  release: (() => void) | undefined
): Promise<void> {
  const ids = new Set(sessionIds);
  await cancelCatalogReads(queryClient, workspaceId, computerId);
  patchCatalogRows(queryClient, computerId, row => (ids.has(row.id) ? null : row));
  void rereadCatalogsAfterDelete(queryClient, workspaceId, sessionIds, computerId).finally(() =>
    release?.()
  );
}
