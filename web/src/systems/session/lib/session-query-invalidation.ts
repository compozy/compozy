import type { InvalidateOptions, Query, QueryClient, QueryKey } from "@tanstack/react-query";

import { queryKeyComputerId, type ComputerId } from "@/lib/computer-scope";
import { rereadWithoutAbort } from "@/lib/reread-without-abort";
import { PROFILE_AGGREGATE } from "@/systems/profiles";

import { isSessionUnavailable } from "../adapters/session-api-errors";
import type { SessionCatalogEventPayload, SessionPayload } from "../types";
import { sessionKeys } from "./query-keys";
import { recordCatalogChanges, recordCatalogSessions } from "./session-catalog-changes";
import { queryKeyHasScope } from "./session-query-policy";

/**
 * A profile-scoped by-id read that answered "not in this profile" for a session the aggregate
 * read found in another profile. Events about that session cannot change this lens's answer, so
 * rereading it on each one only repeats the 404 for as long as the session is active (#1184).
 * A session missing from every profile is not settled here: its deletion reconciliation needs
 * the reread.
 */
function isSettledForeignByIdRead(queryClient: QueryClient, query: Query): boolean {
  const key = query.queryKey;
  if (key[sessionKeys.all.length] !== "by-id") return false;
  const keys = sessionKeys.forComputer(queryKeyComputerId(key) ?? undefined);
  const id = key[keys.all.length + 1];
  if (typeof id !== "string") return false;
  const root = keys.byIdRoot(id);
  if (key.length !== root.length + 1 || !queryKeyHasScope(key, root)) return false;
  const lens = key[root.length];
  if (lens === PROFILE_AGGREGATE) return false;
  if (query.state.status !== "error" || !isSessionUnavailable(query.state.error)) return false;
  // The aggregate's latest answer must be a success naming another owner: a failed refetch keeps
  // stale data, and a session gone since then is the deletion reconciliation's to reread.
  const aggregate = queryClient.getQueryState<SessionPayload>(keys.byId(id, PROFILE_AGGREGATE));
  return (
    aggregate?.status === "success" &&
    aggregate.data !== undefined &&
    aggregate.data.profile_name !== lens
  );
}

/**
 * A layout wake names a workspace. Mark its idle cached sessions stale together.
 * Return the IDs with observed, in-flight or pending reads for individual reconciliation.
 */
export function invalidateIdleLayoutReads(
  client: QueryClient,
  payload: SessionCatalogEventPayload,
  running: ReadonlySet<string>
): Set<string> {
  const ids = new Set<string>();
  const busy = new Set<string>();
  const reads = new Map<Query, string>();
  const base = sessionKeys.all.length;
  for (const query of client.getQueryCache().findAll({ queryKey: sessionKeys.all })) {
    const key = query.queryKey;
    const byId = key[base] === "by-id";
    const id = key[base + (byId ? 1 : 3)];
    if (typeof id !== "string") continue;
    if (byId) {
      const data = query.state.data as SessionPayload | undefined;
      if (data?.workspace_id === payload.workspace_id) ids.add(id);
    } else {
      const detail = sessionKeys.detail(payload.workspace_id, id);
      if (!queryKeyHasScope(key, detail)) continue;
      if (key.length === detail.length) ids.add(id);
      else if (
        !queryKeyHasScope(key, sessionKeys.processes(payload.workspace_id, id)) &&
        !queryKeyHasScope(key, sessionKeys.linkedWork(payload.workspace_id, id))
      )
        continue;
    }
    if (query.getObserversCount() > 0 || query.state.fetchStatus !== "idle") busy.add(id);
    reads.set(query, id);
  }
  if (payload.execution_location_changed) return ids;
  const idle = new Set<string>();
  for (const id of ids) {
    if (busy.has(id) || running.has(id)) continue;
    idle.add(id);
    ids.delete(id);
  }
  if (idle.size > 0) {
    void client.invalidateQueries({
      predicate: query => {
        const id = reads.get(query);
        return id !== undefined && idle.has(id) && !isSettledForeignByIdRead(client, query);
      },
      refetchType: "none",
    });
  }
  return ids;
}

/** Rereads every lens of one session's by-id family, except lenses already settled as foreign. */
export function invalidateSessionByIdReads(
  queryClient: QueryClient,
  sessionId: string,
  {
    computerId,
    cancelRefetch = false,
    ...options
  }: { cancelRefetch?: boolean; computerId?: ComputerId } = {}
): Promise<void> {
  return queryClient.invalidateQueries(
    {
      queryKey: sessionKeys.forComputer(computerId).byIdRoot(sessionId),
      predicate: query => !isSettledForeignByIdRead(queryClient, query),
    },
    { cancelRefetch, ...options }
  );
}

/**
 * Every catalog family that can hold a row of this workspace: its own lists and
 * the All projects aggregate, which keys under the empty workspace segment. A
 * session-scoped reread that skipped the aggregate left those rows to the
 * throttled catalog-stream wake alone.
 */
export function sessionCatalogScopes(workspaceId: string, computerId?: ComputerId): QueryKey[] {
  const keys = sessionKeys.forComputer(computerId);
  const aggregate = keys.workspaceLists("");
  return workspaceId.trim() === "" ? [aggregate] : [keys.workspaceLists(workspaceId), aggregate];
}

export function invalidateWorkspaceSessionCatalog(
  queryClient: QueryClient,
  workspaceId: string,
  computerId?: ComputerId
): Promise<void> {
  return Promise.all(
    sessionCatalogScopes(workspaceId, computerId).map(queryKey =>
      // A first load that runs now can answer without the change, so one more read follows it.
      rereadWithoutAbort(queryClient, { queryKey })
    )
  ).then(() => undefined);
}

export function invalidateSessionMutationQueries(
  queryClient: QueryClient,
  workspaceId: string,
  sessionId: string,
  computerId?: ComputerId
): Promise<void> {
  recordCatalogSessions(queryClient, sessionCatalogScopes(workspaceId, computerId), [sessionId]);
  return invalidateSessionReads(
    queryClient,
    sessionMutationReads(workspaceId, [sessionId], computerId)
  );
}

function sessionMutationReads(
  workspaceId: string,
  sessionIds: readonly string[],
  computerId?: ComputerId
): QueryKey[] {
  const keys = sessionKeys.forComputer(computerId);
  return [
    ...sessionIds.flatMap(sessionId => [
      keys.detail(workspaceId, sessionId),
      // The profile-enforced by-id entries hold the same session under whichever
      // lens read it. A mutation knows the session, not the lens, so it sweeps the
      // whole family rather than guessing which one is on screen.
      keys.byIdRoot(sessionId),
    ]),
    ...sessionCatalogScopes(workspaceId, computerId),
  ];
}

/**
 * Rereads what a confirmed change touched, and settles only when each read on screen started after
 * the change. A plain invalidation can join a read in progress that still has the old rows.
 */
export function rereadSessionMutationQueries(
  queryClient: QueryClient,
  workspaceId: string,
  sessionIds: readonly string[],
  computerId?: ComputerId
): Promise<void> {
  recordCatalogSessions(queryClient, sessionCatalogScopes(workspaceId, computerId), sessionIds);
  return rereadWithoutAbort(
    queryClient,
    sessionReadFilter(queryClient, sessionMutationReads(workspaceId, sessionIds, computerId))
  );
}

/**
 * Rereads the catalogs after a delete, so no read asks for the detail of a session that is gone. The
 * delete of a tree can remove sessions that this client does not know, so it reads whole catalogs.
 */
export function rereadCatalogsAfterDelete(
  queryClient: QueryClient,
  workspaceId: string,
  deletedIds: readonly string[],
  computerId?: ComputerId
): Promise<void> {
  const reads = sessionReadFilter(queryClient, sessionCatalogScopes(workspaceId, computerId));
  const changes = { whole: true, sessionIds: new Set(deletedIds) };
  for (const query of queryClient.getQueryCache().findAll(reads)) {
    recordCatalogChanges(query, changes);
  }
  return rereadWithoutAbort(queryClient, reads);
}

/**
 * Stops the catalog reads that started before a confirmed change, because they can still answer
 * with the old rows. A first load has no rows to keep, so it runs on. The caller must reread the
 * same catalogs. Without a workspace, it covers every catalog of the computer.
 */
export function cancelCatalogReads(
  queryClient: QueryClient,
  workspaceId: string | undefined,
  computerId?: ComputerId
): Promise<void> {
  const scopes =
    workspaceId === undefined
      ? [sessionKeys.forComputer(computerId).lists()]
      : sessionCatalogScopes(workspaceId, computerId);
  return queryClient.cancelQueries({
    predicate: query =>
      query.state.data !== undefined &&
      scopes.some(scope => queryKeyHasScope(query.queryKey, scope)),
  });
}

// A Query belongs to one cache and includes the full computer, scope and filter identity.
// Sharing its window across tails avoids rereading the same sidebar on each session switch.
const activeCatalogRefreshes = new WeakMap<Query, number>();

/**
 * Shortest gap between session detail/history rereads driven by rapid transcript delta bursts.
 * Non-delta wakes (snapshots, terminal events) remain immediate, and `cancelRefetch: false`
 * ensures an in-flight detail read is never aborted into an HTTP 499 storm.
 */
export const SESSION_DELTA_DETAIL_REFRESH_MS = 2_000;

export function createSessionLiveQueryInvalidator(
  queryClient: QueryClient,
  workspaceId: string,
  sessionId: string,
  computerId: ComputerId | undefined,
  intervalMs: number
) {
  const keys = sessionKeys.forComputer(computerId);
  const catalogs = sessionCatalogScopes(workspaceId, computerId);
  const byId = keys.byIdRoot(sessionId);
  const inputQueueKey = keys.inputQueue(workspaceId, sessionId);
  const throttledOwn = [keys.detail(workspaceId, sessionId), keys.history(workspaceId, sessionId)];
  const detailDeltaIntervalMs =
    intervalMs > 0 ? Math.min(intervalMs, SESSION_DELTA_DETAIL_REFRESH_MS) : 0;
  // Inactive, failed and cancelled reads keep their original per-tail cadence. A new
  // tail must still mark them stale or retry them, even inside the shared window.
  const tailRefreshes = new WeakMap<Query, number>();
  const detailRefreshes = new WeakMap<Query, number>();
  return (reason?: "delta") => {
    const now = Date.now();
    // TanStack matches twice, first to invalidate and then to refetch active queries.
    const selected = new Set<Query>();
    const allowThrottledOwn = (query: Query): boolean => {
      if (selected.has(query)) return true;
      if (reason === "delta" && detailDeltaIntervalMs > 0) {
        const last = detailRefreshes.get(query);
        if (last !== undefined && now >= last && now - last < detailDeltaIntervalMs) {
          return false;
        }
      }
      detailRefreshes.set(query, now);
      selected.add(query);
      return true;
    };
    return queryClient.invalidateQueries(
      {
        predicate: query => {
          if (sameSessionReadKey(query.queryKey, inputQueueKey)) return true;
          if (throttledOwn.some(key => sameSessionReadKey(query.queryKey, key))) {
            return allowThrottledOwn(query);
          }
          if (queryKeyHasScope(query.queryKey, byId)) {
            if (isSettledForeignByIdRead(queryClient, query)) return false;
            return allowThrottledOwn(query);
          }
          if (!catalogs.some(key => queryKeyHasScope(query.queryKey, key))) return false;
          if (selected.has(query)) return true;
          const active = query.isActive();
          if (reason === "delta") {
            const stale = query.state.fetchStatus === "idle" && query.state.isInvalidated;
            const last = (active && !stale ? activeCatalogRefreshes : tailRefreshes).get(query);
            if (last !== undefined && now >= last && now - last < intervalMs) return false;
          }
          tailRefreshes.set(query, now);
          if (active) activeCatalogRefreshes.set(query, now);
          recordCatalogChanges(query, { whole: false, sessionIds: new Set([sessionId]) });
          selected.add(query);
          return true;
        },
      },
      { cancelRefetch: false }
    );
  };
}

export function invalidateSessionLiveQueries(
  queryClient: QueryClient,
  workspaceId: string,
  sessionId: string,
  computerId?: ComputerId
): Promise<void> {
  return createSessionLiveQueryInvalidator(queryClient, workspaceId, sessionId, computerId, 0)();
}

/** The context rail's reads: the usage reading and its per-turn compaction markers. */
export function invalidateSessionUsageQueries(
  queryClient: QueryClient,
  workspaceId: string,
  sessionId: string,
  computerId?: ComputerId
): Promise<void> {
  const keys = sessionKeys.forComputer(computerId);
  const reads = [keys.usage(workspaceId, sessionId), keys.usageTurns(workspaceId, sessionId)];
  return rereadWithoutAbort(queryClient, {
    predicate: query => reads.some(key => sameSessionReadKey(query.queryKey, key)),
  });
}

export function invalidateSessionMonitorsQueries(
  queryClient: QueryClient,
  workspaceId: string,
  sessionId: string,
  computerId?: ComputerId
): Promise<void> {
  const monitors = sessionKeys.forComputer(computerId).monitors(workspaceId, sessionId);
  return rereadWithoutAbort(queryClient, {
    predicate: query => sameSessionReadKey(query.queryKey, monitors),
  });
}

/** The session's process list and the operator's left-running aggregate it feeds. */
export function invalidateSessionProcessesQueries(
  queryClient: QueryClient,
  workspaceId: string,
  sessionId: string,
  computerId?: ComputerId
): Promise<void> {
  const keys = sessionKeys.forComputer(computerId);
  return invalidateSessionReads(
    queryClient,
    [keys.processes(workspaceId, sessionId), keys.byIdRoot(sessionId)],
    [keys.processesLeftRunning()]
  );
}

/**
 * Every read that hands a session row, and with it the `profile_name` its row
 * actions scope requests by: the catalog family, every by-id lens, and each
 * session detail. A profile rename relabels those rows, but the All profiles
 * catalog keys on the reserved aggregate rather than a name, so the rename
 * moves no key. Without this reread, row actions keep sending the old name and
 * fail with `profile_not_found` until something else refetches (#1220).
 *
 * Lenses settled as another profile's are reread too: a rename can make the
 * lens's name the owner's, and the aggregate that settled them still holds the
 * old name until this same reread lands.
 */
export function invalidateSessionOwnerLabelReads(queryClient: QueryClient): Promise<void> {
  return queryClient.invalidateQueries({
    predicate: query =>
      queryKeyHasScope(query.queryKey, sessionKeys.lists()) ||
      queryKeyHasScope(query.queryKey, sessionKeys.byIdAll()) ||
      isSessionDetailKey(query.queryKey),
  });
}

function isSessionDetailKey(key: QueryKey): boolean {
  const workspace = key[sessionKeys.all.length + 1];
  const id = key[sessionKeys.all.length + 3];
  return (
    typeof workspace === "string" &&
    typeof id === "string" &&
    sameSessionReadKey(key, sessionKeys.detail(workspace, id))
  );
}

export function invalidateSessionReads(
  queryClient: QueryClient,
  prefixes: readonly QueryKey[],
  exact: readonly QueryKey[] = [],
  options?: InvalidateOptions
): Promise<void> {
  return queryClient.invalidateQueries(sessionReadFilter(queryClient, prefixes, exact), {
    cancelRefetch: false,
    ...options,
  });
}

// Resource/session identities differ near the tail; avoid traversing the
// shared workspace prefix for each unrelated retained read.
function sessionReadFilter(
  queryClient: QueryClient,
  prefixes: readonly QueryKey[],
  exact: readonly QueryKey[] = []
) {
  return {
    predicate: (query: Query) =>
      (exact.some(key => sameSessionReadKey(query.queryKey, key)) ||
        prefixes.some(key => queryKeyHasScope(query.queryKey, key))) &&
      !isSettledForeignByIdRead(queryClient, query),
  };
}

function sameSessionReadKey(left: QueryKey, right: QueryKey): boolean {
  if (left.length !== right.length) return false;
  for (let index = left.length - 1; index >= 0; index--) {
    if (left[index] !== right[index]) return false;
  }
  return true;
}
