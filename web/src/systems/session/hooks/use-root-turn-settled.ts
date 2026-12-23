import { useQueryClient, type Query } from "@tanstack/react-query";
import { useEffect, useEffectEvent } from "react";

import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import type { ComputerId } from "@/lib/computer-scope";

import { sessionKeys } from "../lib/query-keys";
import {
  CHANGES_REFRESH_DEBOUNCE_MS,
  CHANGES_REFRESH_MAX_WAIT_MS,
  createDebouncedRefresh,
} from "../lib/session-changes-loading";
import type { SessionPayload } from "../types";

/** The checkout whose sessions matter, or the one session that names it. */
export type SessionTurnRoot =
  | { kind: "session"; workspaceId: string; sessionId: string; computerId?: ComputerId }
  | { kind: "workspace"; workspaceId: string; worktreeId?: string; computerId?: ComputerId };

interface SessionRows {
  pages?: readonly SessionRows[];
  sessions?: readonly SessionPayload[];
  ancestors?: readonly SessionPayload[];
}

function catalogRows(data: SessionRows | undefined): SessionPayload[] {
  if (Array.isArray(data?.pages)) return data.pages.flatMap(catalogRows);
  return [...(data?.sessions ?? []), ...(data?.ancestors ?? [])];
}

/** The sessions one cached read holds: a list page, or a session's own read. */
function sessionsInQuery(query: Query, computerId: ComputerId): SessionPayload[] {
  const data: unknown = query.state.data;
  if (typeof data !== "object" || data === null) return [];
  const keys = sessionKeys.forComputer(computerId);
  const startsWith = (prefix: readonly unknown[]) =>
    prefix.every((part, index) => query.queryKey[index] === part);
  if (startsWith(keys.lists())) return catalogRows(data as SessionRows);
  const session = data as SessionPayload;
  if (typeof session.id !== "string" || typeof session.workspace_id !== "string") return [];
  const detail = keys.detail(session.workspace_id, session.id);
  const byId = keys.byIdRoot(session.id);
  const isDetail = query.queryKey.length === detail.length && startsWith(detail);
  const isById = query.queryKey.length === byId.length + 1 && startsWith(byId);
  return isDetail || isById ? [session] : [];
}

function runsInRoot(session: SessionPayload, root: SessionTurnRoot): boolean {
  if (session.workspace_id !== root.workspaceId) return false;
  return root.kind === "session"
    ? session.id === root.sessionId
    : (session.worktree_id ?? "") === (root.worktreeId ?? "");
}

/**
 * Calls `onSettled` when a session of this root ends a turn, once for a burst. It reads the turn
 * from the session reads that the catalog stream already keeps current, as the Changes view does:
 * it adds no request, no poll and no stream. A session that no list or view holds is not seen.
 */
export function useRootTurnSettled(root: SessionTurnRoot, onSettled: () => void): void {
  const queryClient = useQueryClient();
  const computerId = useCurrentComputerId(root.computerId);
  const isInRoot = useEffectEvent((session: SessionPayload) => runsInRoot(session, root));
  const settled = useEffectEvent(onSettled);

  useEffect(() => {
    // Each read keeps the turn it saw last: a slow answer of one read, older than the turn, must not
    // take the end of the turn away from the read that knows it. `latest` serves a read that did
    // not hold the session yet.
    const seen = new WeakMap<Query, Map<string, string>>();
    const latest = new Map<string, string>();
    /** Records the turn of one session in one read, and returns the one before it. */
    const record = (query: Query, session: SessionPayload): { previous: string; next: string } => {
      const turns = seen.get(query) ?? new Map<string, string>();
      seen.set(query, turns);
      const next = session.activity?.turn_id ?? "";
      const previous = turns.get(session.id) ?? latest.get(session.id) ?? "";
      turns.set(session.id, next);
      latest.set(session.id, next);
      return { previous, next };
    };
    const cache = queryClient.getQueryCache();
    const scheduler = createDebouncedRefresh({
      delayMs: CHANGES_REFRESH_DEBOUNCE_MS,
      maxWaitMs: CHANGES_REFRESH_MAX_WAIT_MS,
      onRefresh: () => settled(),
    });
    const observe = (query: Query) => {
      for (const session of sessionsInQuery(query, computerId)) {
        const { previous, next } = record(query, session);
        if (previous !== "" && next !== previous && isInRoot(session)) scheduler.signal();
      }
    };
    for (const query of cache.getAll()) {
      for (const session of sessionsInQuery(query, computerId)) record(query, session);
    }
    const unsubscribe = cache.subscribe(event => {
      if (event.type === "updated" && event.action.type === "success") observe(event.query);
    });
    return () => {
      unsubscribe();
      scheduler.cancel();
    };
  }, [computerId, queryClient]);
}
