import type { QueryClient } from "@tanstack/react-query";

import type { ComputerId } from "@/lib/computer-scope";

import type { SessionPayload } from "../types";
import { departedSession, sessionDeparturesStore } from "../stores/session-departures-store";
import { cancelSessionReads, patchCatalogRows, patchSessionReads } from "./session-catalog-patch";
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
  void showConfirmed(queryClient, confirmed, computerId)
    .then(() => rereadSessionMutationQueries(queryClient, workspaceId, sessionIds, computerId))
    .finally(() => {
      settleDepartedRows(queryClient, sessionIds, computerId, confirmed);
      release?.();
    });
}

/** The fields that an archive, a move to Later, and the stop before them change. */
function withConfirmedPlace(session: SessionPayload, confirmed: SessionPayload): SessionPayload {
  return {
    ...session,
    state: confirmed.state,
    badge: session.state === confirmed.state ? session.badge : confirmed.badge,
    archived_at: confirmed.archived_at,
    later: confirmed.later,
    returned_from_later_at: confirmed.returned_from_later_at,
  };
}

async function showConfirmed(
  queryClient: QueryClient,
  confirmed: SessionPayload | undefined,
  computerId?: ComputerId
): Promise<void> {
  if (!confirmed) return;
  await cancelSessionReads(queryClient, computerId, new Set([confirmed.id]));
  patchSessionReads(queryClient, computerId, session =>
    session.id === confirmed.id ? withConfirmedPlace(session, confirmed) : session
  );
}

/**
 * The reread skips a catalog that no view shows, and one can fail. Such a catalog still has the row
 * as it was, and would show it again. A search that includes the archive and Later keeps the row
 * with its new state. An Undo already took its row out of the departures.
 */
function settleDepartedRows(
  queryClient: QueryClient,
  sessionIds: readonly string[],
  computerId?: ComputerId,
  confirmed?: SessionPayload
): void {
  const ids = new Set(sessionIds);
  const { rows } = sessionDeparturesStore.getSnapshot().context;
  patchCatalogRows(queryClient, computerId, row =>
    ids.has(row.id) ? departedSession(rows, row, confirmed) : row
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
