import type { InvalidateQueryFilters, Query, QueryClient } from "@tanstack/react-query";

/** The longest wait for a read in progress. A connection can stop without an error. */
const STUCK_READ_MS = 30_000;

/** The follow-up that a query waits for. More changes during the same read add no second one. */
const followUps = new WeakMap<Query, Promise<void>>();

/** Answers false when the read is still in progress at the end of the wait. */
function settles(read: Promise<unknown>): Promise<boolean> {
  return new Promise(resolve => {
    const timer = setTimeout(() => resolve(false), STUCK_READ_MS);
    const settled = () => {
      clearTimeout(timer);
      resolve(true);
    };
    void read.then(settled, settled);
  });
}

async function rereadAfter(queryClient: QueryClient, query: Query, read: Promise<unknown>) {
  const settled = await settles(read);
  // A change from here on can be newer than the next read, so it asks for its own follow-up.
  followUps.delete(query);
  await queryClient.invalidateQueries(
    { predicate: candidate => candidate === query },
    { cancelRefetch: !settled }
  );
}

/**
 * Rereads queries after a change that arrived on a stream. A plain invalidation aborts the read in
 * progress and starts it again, so a slow read never completes while changes keep arriving. Here
 * that read completes, and one more read then collects the changes that it could not see.
 *
 * Use a plain invalidation when the result of an action must show at once.
 */
export async function rereadWithoutAbort(
  queryClient: QueryClient,
  filters: InvalidateQueryFilters
): Promise<void> {
  const trailing: Promise<void>[] = [];
  for (const query of queryClient.getQueryCache().findAll(filters)) {
    const read = query.promise;
    if (query.state.fetchStatus === "idle" || !read) continue;
    const followUp = followUps.get(query) ?? rereadAfter(queryClient, query, read);
    followUps.set(query, followUp);
    trailing.push(followUp);
  }
  await Promise.all([
    queryClient.invalidateQueries(filters, { cancelRefetch: false }),
    ...trailing,
  ]);
}
