import type { InvalidateOptions, Query, QueryClient, QueryKey } from "@tanstack/react-query";

import { queryKeyComputerId, type ComputerId } from "@/lib/computer-scope";
import { PROFILE_AGGREGATE } from "@/systems/profiles";

import { isSessionUnavailable } from "../adapters/session-api-errors";
import type { SessionPayload } from "../types";
import { sessionKeys } from "./query-keys";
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
function sessionCatalogScopes(workspaceId: string, computerId?: ComputerId): QueryKey[] {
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
      queryClient.invalidateQueries({ queryKey }, { cancelRefetch: false })
    )
  ).then(() => undefined);
}

export function invalidateSessionMutationQueries(
  queryClient: QueryClient,
  workspaceId: string,
  sessionId: string,
  computerId?: ComputerId
): Promise<void> {
  const keys = sessionKeys.forComputer(computerId);
  return invalidateSessionReads(queryClient, [
    keys.detail(workspaceId, sessionId),
    // The profile-enforced by-id entries hold the same session under whichever
    // lens read it. A mutation knows the session, not the lens, so it sweeps the
    // whole family rather than guessing which one is on screen.
    keys.byIdRoot(sessionId),
    ...sessionCatalogScopes(workspaceId, computerId),
  ]);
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

const queuedUsageRereads = new WeakMap<Query, Promise<void>>();

/**
 * Rereads one query after the read in progress, if there is one. That read can predate the change,
 * but its result is still newer than the data on screen, and canceling it on a busy daemon starts
 * the same work again. Each later change before it settles shares the one reread.
 */
function rereadAfterCurrentRead(queryClient: QueryClient, query: Query): Promise<void> {
  const reread = () =>
    queryClient.invalidateQueries(
      { predicate: candidate => candidate === query },
      { cancelRefetch: false }
    );
  if (query.state.fetchStatus !== "fetching") return reread();
  const queued = queuedUsageRereads.get(query);
  if (queued) return queued;
  const settle = () => {
    queuedUsageRereads.delete(query);
    return reread();
  };
  // A fetch of a query that already reads returns the read in progress.
  const next = query.fetch(undefined, { cancelRefetch: false }).then(settle, settle);
  queuedUsageRereads.set(query, next);
  return next;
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
  const queries = queryClient.getQueryCache().findAll({
    predicate: query => reads.some(key => sameSessionReadKey(query.queryKey, key)),
  });
  return Promise.all(queries.map(query => rereadAfterCurrentRead(queryClient, query))).then(
    () => undefined
  );
}

export function invalidateSessionMonitorsQueries(
  queryClient: QueryClient,
  workspaceId: string,
  sessionId: string,
  computerId?: ComputerId
): Promise<void> {
  return invalidateSessionReads(
    queryClient,
    [],
    [sessionKeys.forComputer(computerId).monitors(workspaceId, sessionId)],
    { cancelRefetch: true }
  );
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
  // Resource/session identities differ near the tail; avoid traversing the
  // shared workspace prefix for each unrelated retained read.
  return queryClient.invalidateQueries(
    {
      predicate: query =>
        (exact.some(key => sameSessionReadKey(query.queryKey, key)) ||
          prefixes.some(key => queryKeyHasScope(query.queryKey, key))) &&
        !isSettledForeignByIdRead(queryClient, query),
    },
    { cancelRefetch: false, ...options }
  );
}

function sameSessionReadKey(left: QueryKey, right: QueryKey): boolean {
  if (left.length !== right.length) return false;
  for (let index = left.length - 1; index >= 0; index--) {
    if (left[index] !== right[index]) return false;
  }
  return true;
}
