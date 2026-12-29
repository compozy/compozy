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
}

const recorded = new WeakMap<Query, CatalogChanges>();

export function isWholeCatalogKey(queryKey: QueryKey): boolean {
  return queryKey.at(-1) === SESSION_CATALOG_ALL_PAGES;
}

/** Adds the changes to the ones that the query did not read yet. */
export function recordCatalogChanges(query: Query, { whole, sessionIds }: CatalogChanges): void {
  if (!isWholeCatalogKey(query.queryKey)) return;
  const known = recorded.get(query);
  recorded.set(query, {
    whole: whole || known?.whole === true,
    sessionIds: new Set([...(known?.sessionIds ?? []), ...sessionIds]),
  });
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
