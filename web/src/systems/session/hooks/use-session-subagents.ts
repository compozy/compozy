import {
  hashKey,
  notifyManager,
  useInfiniteQuery,
  useQueryClient,
  type QueryClient,
} from "@tanstack/react-query";
import { useCallback, useEffect, useSyncExternalStore } from "react";

import { useCurrentComputerId } from "@/hooks/use-current-computer-id";
import { isRemoteComputerId, type ComputerId } from "@/lib/computer-scope";
import { cancelSubagent, returnSubagent } from "../adapters/subagent-api";
import type { SubagentView } from "../components/subagents/types";
import { sessionDetailOptions } from "../lib/query-options";
import { sessionKeys } from "../lib/query-keys";
import { patchSubagentReads } from "../lib/subagent-cache-patch";
import { subagentViewFromPayload } from "../lib/subagent-payload";
import { SUBAGENT_LIST_PAGE_SIZE, sessionSubagentsOptions } from "../lib/subagent-query-options";
import type { SubagentRoster } from "../lib/subagent-roster";
import { useSubagentComputers } from "./use-subagent-computers";

function subscribeIdle(): () => void {
  return () => undefined;
}

export interface SessionSubagentsModel {
  subagents: readonly SubagentView[];
  /**
   * The rows are the whole answer, even when empty: the stream roster, or a list
   * read with every page in.
   */
  complete: boolean;
  /** A complete answer confirmed by the live stream or a finished read after mounting. */
  confirmed: boolean;
  /** The list read failed and no stream roster stands in. */
  failed: boolean;
  /** Re-reads the list after a failure. */
  retry: () => void;
  /** Cancels one delegated subagent; rejects so the row raises its stop-failed toast. */
  stop: (subagent: SubagentView) => Promise<unknown>;
  /** Asks the other computer again for what did not come back; rejects when it refuses. */
  returnResults: (subagent: SubagentView) => Promise<unknown>;
}

export interface SessionSubagentsOptions {
  computerId?: ComputerId;
  /** Read nothing while false (a closed hover preview). */
  enabled?: boolean;
  /**
   * Walk every list page. The inspector roster pins failures across the whole
   * set; a five-row preview reads one page.
   */
  allPages?: boolean;
  /**
   * Fall back to the paged list route while the stream roster is not live.
   * False reads only the stream roster: a host that is always mounted reads
   * the list once the session reports subagents or the operator asks.
   */
  coldRead?: boolean;
  /** Confirm cached absence with a new read for this observer. */
  confirmOnMount?: boolean;
}

/**
 * The parent's stream-fed roster, only while it is live: the parent's thread is
 * mounted and observing it (that thread owns the session stream writing it), a
 * snapshot arrived, and no row awaits reconnect confirmation. It is read
 * without adding an observer, so the observer count is exactly the threads
 * holding the stream. The snapshot holds the newest 200 rows, so a full
 * snapshot defers to the list route.
 */
export function useLiveSubagentRoster(
  workspaceId: string,
  sessionId: string,
  enabled: boolean,
  computerId?: ComputerId
): SubagentRoster | null {
  const cache = useQueryClient().getQueryCache();
  const queryHash = hashKey(
    sessionKeys.forComputer(computerId).subagentRoster(workspaceId, sessionId)
  );
  // Other sessions and background queries must not wake every roster reader.
  const subscribe = useCallback(
    (notify: () => void) => {
      const scheduledNotify = notifyManager.batchCalls(notify);
      return cache.subscribe(event => {
        if (event.query.queryHash === queryHash) scheduledNotify();
      });
    },
    [cache, queryHash]
  );
  const find = useCallback(() => cache.get<SubagentRoster>(queryHash), [cache, queryHash]);
  const readData = useCallback(() => find()?.state.data, [find]);
  const readObservers = useCallback(() => find()?.getObserversCount() ?? 0, [find]);
  const data = useSyncExternalStore(enabled ? subscribe : subscribeIdle, readData);
  const observers = useSyncExternalStore(enabled ? subscribe : subscribeIdle, readObservers);
  if (!enabled || !data || observers === 0 || data.snapshotPending || data.staleIds.size > 0)
    return null;
  return data.rows.length >= SUBAGENT_LIST_PAGE_SIZE ? null : data;
}

/**
 * Direct subagents of one parent session (S9 preview, S10 roster). While the
 * parent's session stream is open its roster feeds the rows and no list request
 * runs; otherwise the paged list route serves a cold read. The population is
 * the parent's direct children, never the workspace. Failed page walks wait for
 * explicit retry; cancellation refreshes the parent owner before dispatch.
 */
export function useSessionSubagents(
  workspaceId: string,
  sessionId: string,
  {
    computerId: owner,
    enabled = true,
    allPages = true,
    coldRead = true,
    confirmOnMount = false,
  }: SessionSubagentsOptions = {}
): SessionSubagentsModel {
  const queryClient = useQueryClient();
  const computerId = useCurrentComputerId(owner);
  const withComputers = useSubagentComputers(computerId);
  const scoped = enabled && workspaceId !== "" && sessionId !== "";
  const canReadCatalog = scoped && coldRead;
  const live = useLiveSubagentRoster(workspaceId, sessionId, scoped, computerId);
  const catalogActive = canReadCatalog && live === null;
  const query = usePagedSubagents(workspaceId, sessionId, catalogActive, computerId, {
    allPages,
    confirmOnMount,
  });
  const complete = catalogActive && query.isSuccess && !query.hasNextPage;
  const catalogRows = catalogActive ? query.data?.pages : undefined;
  const rows =
    live?.rows ?? catalogRows?.flatMap(page => page.subagents.map(subagentViewFromPayload)) ?? [];

  return {
    subagents: rows.map(withComputers),
    complete: live !== null || complete,
    confirmed: live !== null || (complete && query.isFetchedAfterMount && !query.isFetching),
    failed: catalogActive && query.isError,
    retry: () => {
      if (catalogActive) void query.refetch();
    },
    stop: subagent =>
      stopSubagent(queryClient, workspaceId, sessionId, live !== null, subagent, computerId),
    returnResults: subagent =>
      returnSubagentResults(queryClient, workspaceId, sessionId, subagent, computerId),
  };
}

/** Own the cold list read and its page walk separately from live roster selection. */
function usePagedSubagents(
  workspaceId: string,
  sessionId: string,
  enabled: boolean,
  computerId: ComputerId,
  { allPages, confirmOnMount }: SessionSubagentsOptions
) {
  const query = useInfiniteQuery({
    ...sessionSubagentsOptions(workspaceId, sessionId, computerId),
    enabled,
    ...(confirmOnMount ? { refetchOnMount: "always" as const } : {}),
  });
  const { hasNextPage, isFetching, isFetchingNextPage, fetchNextPage, isError } = query;
  useEffect(() => {
    if (enabled && allPages && hasNextPage && !isFetching && !isFetchingNextPage && !isError)
      void fetchNextPage().catch(() => undefined);
  }, [enabled, allPages, hasNextPage, isFetching, isFetchingNextPage, fetchNextPage, isError]);
  return query;
}

/** Resolve the current parent owner before cancellation, then refresh cold readers. */
async function stopSubagent(
  queryClient: QueryClient,
  workspaceId: string,
  sessionId: string,
  live: boolean,
  subagent: SubagentView,
  computerId: ComputerId
): Promise<void> {
  const parent = await queryClient.fetchQuery({
    ...sessionDetailOptions(workspaceId, sessionId, computerId),
    staleTime: 0,
  });
  if (isRemoteComputerId(computerId)) {
    await cancelSubagent(workspaceId, subagent.id, parent.profile_name, "", computerId);
  } else {
    await cancelSubagent(workspaceId, subagent.id, parent.profile_name);
  }
  if (!live) {
    await queryClient.invalidateQueries({
      queryKey: sessionKeys.forComputer(computerId).subagents(workspaceId, sessionId),
    });
  }
}

/**
 * The answer shows the parts as pending at once. Each list read then confirms them, also after a
 * refusal, because a refusal means that the rows here are old.
 */
async function returnSubagentResults(
  queryClient: QueryClient,
  workspaceId: string,
  sessionId: string,
  subagent: SubagentView,
  computerId: ComputerId
): Promise<void> {
  const parent = await queryClient.fetchQuery({
    ...sessionDetailOptions(workspaceId, sessionId, computerId),
    staleTime: 0,
  });
  try {
    const answer = subagentViewFromPayload(
      await returnSubagent(workspaceId, subagent.id, parent.profile_name, computerId)
    );
    const { code_return, file_return } = answer;
    patchSubagentReads(queryClient, computerId, row =>
      row.id === subagent.id ? { ...row, code_return, file_return } : row
    );
  } finally {
    await queryClient.invalidateQueries({
      queryKey: sessionKeys.forComputer(computerId).subagents(workspaceId, sessionId),
    });
  }
}
