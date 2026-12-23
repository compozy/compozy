import { useQueryClient, type Query } from "@tanstack/react-query";
import { useEffect, useEffectEvent } from "react";

import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import type { ComputerId } from "@/lib/computer-scope";

import { sessionKeys } from "../lib/query-keys";
import { parseTimestampNanos } from "../lib/session-labels-sort-tuple";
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

/** The newest turn that any read reported for a session. */
interface LatestTurn {
  id: string;
  startedAt: bigint;
  ended: boolean;
}

/**
 * Takes one answer about a session into `latest`, and tells whether it ends the turn held there.
 * An ended turn stays held until a newer one starts, so a late answer that still shows it running
 * does not end it again. One turn for each session keeps the record small.
 *
 * Answers of several reads can arrive out of order. The daemon sets `updated_at` when a turn starts
 * and when it ends, so an idle answer from before the start of the turn is older than the turn. An
 * idle answer without a time counts as new: a refresh too many is cheap, a missed one is not.
 */
function endsTurn(latest: Map<string, LatestTurn>, session: SessionPayload): boolean {
  const held = latest.get(session.id);
  const id = session.activity?.turn_id ?? "";
  if (id === "") {
    const answeredAt = parseTimestampNanos(session.updated_at);
    if (!held || held.ended || (answeredAt !== 0n && answeredAt < held.startedAt)) return false;
    latest.set(session.id, { ...held, ended: true });
    return true;
  }
  const startedAt = parseTimestampNanos(session.activity?.turn_started_at);
  if (held && (held.id === id || startedAt < held.startedAt)) return false;
  latest.set(session.id, { id, startedAt, ended: false });
  return held !== undefined && !held.ended;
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
    const latest = new Map<string, LatestTurn>();
    const cache = queryClient.getQueryCache();
    const scheduler = createDebouncedRefresh({
      delayMs: CHANGES_REFRESH_DEBOUNCE_MS,
      maxWaitMs: CHANGES_REFRESH_MAX_WAIT_MS,
      onRefresh: () => settled(),
    });
    const observe = (query: Query) => {
      for (const session of sessionsInQuery(query, computerId)) {
        if (endsTurn(latest, session) && isInRoot(session)) scheduler.signal();
      }
    };
    for (const query of cache.getAll()) {
      for (const session of sessionsInQuery(query, computerId)) endsTurn(latest, session);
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
