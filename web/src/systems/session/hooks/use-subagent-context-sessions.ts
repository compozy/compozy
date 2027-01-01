import { useLocale } from "@compozy/i18n/react";
import { useQueries, useQueryClient } from "@tanstack/react-query";

import { SessionNotFoundError } from "../adapters/session-api-errors";
import { SESSION_NAME_STALE_TIME_MS, sessionDetailOptions } from "../lib/query-options";
import { buildSessionListShelfThreads } from "../lib/session-list-threads";
import type { SessionListShelf } from "../lib/session-list-shelf";
import { sessionRowKeyFor } from "../lib/session-row-ref";
import {
  subagentContextRequests,
  withSubagentContext,
  type SubagentContextRequest,
} from "../lib/session-subagent-context";
import type { SessionPayload } from "../types";

/** Lineage depth is unbounded (ADR-003); the walk still never loops forever on bad data. */
const MAX_CONTEXT_READS = 64;

/**
 * The page plus the ancestor rows a viewed or matched subagent needs to nest
 * (S9). Ancestors are read through the session detail query, one hop per
 * resolution, so a chain loads parent by parent; cached hops resolve in the
 * same render. Rows appear once their chain is known.
 */
export function useSubagentContextSessions(
  sessions: readonly SessionPayload[],
  revealed: SessionPayload | null | undefined,
  searching: boolean,
  archiveShelf = false,
  filtering = false
): readonly SessionPayload[] {
  const queryClient = useQueryClient();
  const loaded = new Map<string, SessionPayload>();
  const deleted = new Set<string>();
  const reads: SubagentContextRequest[] = [];
  for (let hop = 0; hop < MAX_CONTEXT_READS; hop++) {
    const pending = subagentContextRequests({
      sessions,
      loaded,
      deleted,
      revealed,
      searching,
      archiveShelf,
      filtering,
    });
    let resolved = false;
    for (const request of pending) {
      reads.push(request);
      const { queryKey } = sessionDetailOptions(
        request.workspaceId,
        request.sessionId,
        request.computerId
      );
      const key = sessionRowKeyFor({ id: request.sessionId, computerId: request.computerId });
      const cached = queryClient.getQueryData<SessionPayload>(queryKey);
      if (cached) {
        loaded.set(key, cached);
        resolved = true;
      } else if (queryClient.getQueryState(queryKey)?.error instanceof SessionNotFoundError) {
        // The ancestor is gone; its descendants still show, labelled (COPY.md).
        deleted.add(key);
        resolved = true;
      }
    }
    if (!resolved) break;
  }
  // Subscribing re-renders when a pending hop lands, which resolves the next one.
  useQueries({
    queries: reads.map(request => ({
      ...sessionDetailOptions(request.workspaceId, request.sessionId, request.computerId),
      staleTime: SESSION_NAME_STALE_TIME_MS,
      refetchInterval: false as const,
    })),
  });
  return withSubagentContext({
    sessions,
    loaded,
    deleted,
    revealed,
    searching,
    archiveShelf,
    filtering,
  });
}

/**
 * A list's threads with the subagent context nested in (S9). Every list path reads its rows
 * through this: the flat list, each group, each computer and the merged computers list alike, so
 * a matched or archived subagent nests under its parent wherever the list shows it.
 */
export function useSessionListContextThreads(
  sessions: readonly SessionPayload[],
  options: {
    search: string;
    shelf: SessionListShelf;
    /** Facets narrow the list: its subagent rows are matches that stay rows. */
    filtering?: boolean;
    revealed?: SessionPayload | null;
  }
) {
  const locale = useLocale();

  const listed = useSubagentContextSessions(
    sessions,
    // The Always-on shelf lists only its agents: a revealed subagent would stand as a row of its own.
    options.shelf === "always_on" ? null : (options.revealed ?? null),
    options.search.trim() !== "",
    options.shelf === "archive",
    options.filtering === true
  );
  return {
    listed,
    threads: buildSessionListShelfThreads(options.shelf, listed, "", undefined, locale),
  };
}
