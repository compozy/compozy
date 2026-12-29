import { createStore } from "@xstate/store";
import type { Query, QueryClient } from "@tanstack/react-query";

import type { ComputerId } from "@/lib/computer-scope";

import type { SessionSearchPreviewRequest } from "../types";
import { sessionKeys } from "./query-keys";
import type { SessionSearchAnswer } from "./session-search-options";
import { queryKeyHasScope } from "./session-query-policy";

/**
 * Counts the times that cached message text lost its source. A screen that keeps earlier rows while
 * a new answer comes drops them when this changes.
 */
export const sessionSearchRemovalStore = createStore({
  context: { count: 0 },
  on: {
    textRemoved: context => ({ count: context.count + 1 }),
  },
});

function searchReads(
  queryClient: QueryClient,
  computerId: ComputerId | undefined,
  matches: (query: Query) => boolean = () => true
): Set<Query> {
  const keys = sessionKeys.forComputer(computerId);
  const searches = keys.searches();
  const previews = keys.searchPreviews();
  return new Set(
    queryClient.getQueryCache().findAll({
      predicate: query =>
        (queryKeyHasScope(query.queryKey, searches) ||
          queryKeyHasScope(query.queryKey, previews)) &&
        matches(query),
    })
  );
}

function dropUnseen(queryClient: QueryClient, reads: ReadonlySet<Query>): void {
  queryClient.removeQueries({
    predicate: query => reads.has(query) && query.getObserversCount() === 0,
  });
  sessionSearchRemovalStore.trigger.textRemoved();
}

/** Clears the text of the reads now. The ones on screen load again. */
function clearReads(queryClient: QueryClient, reads: ReadonlySet<Query>): Promise<void> {
  if (reads.size === 0) return Promise.resolve();
  // The reset also cancels a request that can predate the removal.
  const loaded = queryClient.resetQueries({ predicate: query => reads.has(query) });
  dropUnseen(queryClient, reads);
  return loaded;
}

/**
 * Forgets every search and preview of one computer after a rewind, a clear or a delete succeeds
 * there. A request on its way has no rows to compare yet, so none of them is an exception.
 */
export function withdrawSessionSearches(queryClient: QueryClient, computerId?: ComputerId): void {
  void clearReads(queryClient, searchReads(queryClient, computerId));
}

/** The answer has a row or a message of one of the sessions, also of a child under a row. */
function showsSession({ queryKey, state }: Query, ids: ReadonlySet<string>): boolean {
  if (queryKeyHasScope(queryKey, sessionKeys.searchPreviews())) {
    const request = queryKey.at(-1) as SessionSearchPreviewRequest;
    return ids.has(request.session_id);
  }
  const answer = state.data as SessionSearchAnswer | undefined;
  if (answer === undefined) return false;
  return (
    answer.sessions.some(
      ({ session, child, match }) =>
        ids.has(session.id) ||
        (child != null && ids.has(child.session_id)) ||
        (match != null && ids.has(match.session_id))
    ) ||
    answer.messages.some(
      ({ session, match }) => ids.has(session.id) || ids.has(match.session_id)
    ) ||
    answer.targets.some(({ session, match }) => ids.has(session.id) || ids.has(match.session_id))
  );
}

/** The first request of a read. It has nothing to refresh until it settles. */
function isFirstLoad({ state }: Query): boolean {
  return state.fetchStatus === "fetching" && state.data === undefined;
}

/**
 * Loads one read again. Its rows stay on screen until the new answer comes. Without a new answer they
 * can still have removed text, so then they leave, and the read shows as a failed one.
 */
async function reread(queryClient: QueryClient, query: Query): Promise<void> {
  const { dataUpdateCount, errorUpdateCount } = query.state;
  await queryClient.invalidateQueries({ queryKey: query.queryKey, exact: true });
  const { state } = query;
  if (state.dataUpdateCount !== dataUpdateCount || state.data === undefined) return;
  if (query.getObserversCount() === 0) {
    // The screen left before the answer, and it can come back to this entry.
    queryClient.getQueryCache().remove(query);
  } else if (state.errorUpdateCount !== errorUpdateCount) {
    query.setState({ data: undefined });
    sessionSearchRemovalStore.trigger.textRemoved();
  }
}

/** Drops the reads that no screen shows, and loads the other ones again. */
async function rereadShown(queryClient: QueryClient, reads: ReadonlySet<Query>): Promise<void> {
  if (reads.size === 0) return;
  dropUnseen(queryClient, reads);
  const shown = [...reads].filter(query => query.getObserversCount() > 0);
  await Promise.all(shown.map(query => reread(queryClient, query)));
}

/** What a catalog event tells about a session: it changed, or it is gone. */
type SessionChange = "changed" | "deleted";

async function rereadSessions(
  queryClient: QueryClient,
  changes: ReadonlyMap<string, SessionChange>
): Promise<void> {
  const deleted = new Set([...changes].flatMap(([id, kind]) => (kind === "deleted" ? [id] : [])));
  const cleared =
    deleted.size > 0
      ? clearReads(
          queryClient,
          searchReads(queryClient, undefined, query => showsSession(query, deleted))
        )
      : undefined;
  // An event does not say if the change removed text, so the rows on screen wait for the new read.
  const changed = new Set(changes.keys());
  const reads = searchReads(
    queryClient,
    undefined,
    query => !isFirstLoad(query) && showsSession(query, changed)
  );
  await Promise.all([cleared, rereadShown(queryClient, reads)]);
}

/** Rereads the searches that show a session of this computer after a catalog event about it. */
export function createSessionSearchReconciler(queryClient: QueryClient) {
  const pending = new Map<string, SessionChange>();
  let running = false;
  let closed = false;
  const flush = async () => {
    running = true;
    try {
      while (!closed && pending.size > 0) {
        const changes = new Map(pending);
        pending.clear();
        const ids = new Set(changes.keys());
        // A request on its way can predate the change, and its rows are not known yet.
        const started = searchReads(
          queryClient,
          undefined,
          query =>
            isFirstLoad(query) ||
            (query.state.fetchStatus === "fetching" && !showsSession(query, ids))
        );
        const older = [...started].flatMap(({ promise }) => (promise ? [promise] : []));
        await rereadSessions(queryClient, changes);
        if (older.length === 0) continue;
        await Promise.allSettled(older);
        if (!closed) await rereadSessions(queryClient, changes);
      }
    } finally {
      running = false;
    }
  };
  return {
    wake(sessionId: string, change: SessionChange) {
      if (closed) return;
      if (pending.get(sessionId) !== "deleted") pending.set(sessionId, change);
      if (!running) void flush();
    },
    /**
     * Events can be lost while the stream is down, so every search of this computer rereads. A first
     * load can predate a lost removal, so it starts again.
     */
    reconnect() {
      const loading = searchReads(queryClient, undefined, isFirstLoad);
      const loaded = searchReads(queryClient, undefined, query => !loading.has(query));
      void clearReads(queryClient, loading);
      void rereadShown(queryClient, loaded);
    },
    close() {
      closed = true;
      pending.clear();
    },
  };
}
