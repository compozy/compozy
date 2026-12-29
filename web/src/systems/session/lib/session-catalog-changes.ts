/**
 * Which sessions changed since the last read of a query that holds a whole catalog. An event that
 * names a session records it here, and the next read of that query asks only for these sessions. A
 * read without a record reads everything.
 */
import type { Query, QueryClient, QueryKey } from "@tanstack/react-query";

import { SESSION_CATALOG_ALL_PAGES } from "./query-keys";

export interface CatalogChanges {
  /** True after a gap or a change that names no session. */
  whole: boolean;
  sessionIds: ReadonlySet<string>;
  /**
   * Sessions that the page of the newest sessions did not have, and that need a read of their own.
   * The value is the oldest activity of that page, in milliseconds.
   */
  older?: ReadonlyMap<string, number>;
  /** True when the next read starts with `older`, so new events cannot hold it back. */
  olderFirst?: boolean;
}

const recorded = new WeakMap<Query, CatalogChanges>();

export function isWholeCatalogKey(queryKey: QueryKey): boolean {
  return queryKey.at(-1) === SESSION_CATALOG_ALL_PAGES;
}

/** Adds the changes to the ones that the query did not read yet. */
export function recordCatalogChanges(query: Query, changes: CatalogChanges): void {
  if (!isWholeCatalogKey(query.queryKey)) return;
  const known = recorded.get(query);
  recorded.set(query, {
    whole: changes.whole || known?.whole === true,
    sessionIds: new Set([...(known?.sessionIds ?? []), ...changes.sessionIds]),
    older: new Map([...(known?.older ?? []), ...(changes.older ?? [])]),
    olderFirst: changes.olderFirst ?? known?.olderFirst,
  });
}

/** True while the query has changes that no read took. */
export function hasCatalogChanges(query: Query): boolean {
  return recorded.has(query);
}

/** Records the sessions of an action in each whole catalog under one of the `scopes`. */
export function recordCatalogSessions(
  client: QueryClient,
  scopes: readonly QueryKey[],
  sessionIds: readonly string[]
): void {
  const changes = { whole: false, sessionIds: new Set(sessionIds) };
  for (const queryKey of scopes) {
    for (const query of client.getQueryCache().findAll({ queryKey })) {
      recordCatalogChanges(query, changes);
    }
  }
}

/** Gives the changes to the read that starts now. A read that fails must record them again. */
export function takeCatalogChanges(query: Query): CatalogChanges | undefined {
  const changes = recorded.get(query);
  recorded.delete(query);
  return changes;
}
