/**
 * Puts the confirmed result of an action in the cached catalogs. The reread that follows can take
 * seconds, and a catalog that no view shows is not read again until it mounts.
 */
import type { Query, QueryClient, QueryKey } from "@tanstack/react-query";

import type { ComputerId } from "@/lib/computer-scope";

import type { SessionListFilters, SessionPayload } from "../types";
import { sessionKeys } from "./query-keys";
import { catalogRows, mapCatalogRows } from "./session-catalog-sharing";
import { sessionListParentId } from "./session-hierarchy";
import { queryKeyHasScope } from "./session-query-policy";

/** The filters of a query that holds session rows. */
export function catalogQueryFilters(queryKey: QueryKey): SessionListFilters | undefined {
  const family = sessionKeys.lists().length + 1;
  const kind = queryKey[family];
  if (kind === "board" || kind === "page") return queryKey[family + 1] as SessionListFilters;
  return typeof kind === "object" && kind !== null ? (kind as SessionListFilters) : undefined;
}

/** Changes cached data without the claim that it is fresh. A stale query stays stale. */
export function patchCachedQuery(
  client: QueryClient,
  query: Query,
  change: (data: unknown) => unknown
): void {
  const { data, dataUpdatedAt, isInvalidated } = query.state;
  if (data === undefined) return;
  const next = change(data);
  if (next === data) return;
  client.setQueryData(query.queryKey, next, { updatedAt: dataUpdatedAt });
  if (isInvalidated) query.invalidate();
}

function catalogQueries(client: QueryClient, computerId?: ComputerId): Query[] {
  return client.getQueryCache().findAll({ queryKey: sessionKeys.forComputer(computerId).lists() });
}

/** Every session row that the catalogs of one computer hold. */
export function cachedCatalogRows(client: QueryClient, computerId?: ComputerId): SessionPayload[] {
  return catalogQueries(client, computerId).flatMap(query => catalogRows(query.state.data));
}

/** The root and every session below it in the cached rows. */
export function cachedFamilyIds(rows: readonly SessionPayload[], rootId: string): Set<string> {
  const ids = new Set([rootId]);
  let known = 0;
  while (known < ids.size) {
    known = ids.size;
    for (const row of rows) if (ids.has(sessionListParentId(row))) ids.add(row.id);
  }
  return ids;
}

/**
 * Changes the rows of one computer in each cached catalog, also in the ones that no view shows. A
 * row that moves to a column outside a read leaves that read. Null removes the row.
 */
export function patchCatalogRows(
  client: QueryClient,
  computerId: ComputerId | undefined,
  change: (row: SessionPayload) => SessionPayload | null
): void {
  for (const query of catalogQueries(client, computerId)) {
    const columns = catalogQueryFilters(query.queryKey)?.board_column;
    patchCachedQuery(client, query, data =>
      mapCatalogRows(data, row => {
        const next = change(row);
        const leaves =
          next !== null &&
          next.board_column !== row.board_column &&
          columns !== undefined &&
          columns.length > 0 &&
          !columns.includes(next.board_column);
        return leaves ? null : next;
      })
    );
  }
}

/** The detail of a session, and its read by ID in each profile. Neither is a catalog. */
function isSessionRead(queryKey: QueryKey, computerId?: ComputerId): boolean {
  const keys = sessionKeys.forComputer(computerId);
  const byId = keys.byIdAll();
  // A longer key holds another read of the same session, for example its descendants.
  if (queryKeyHasScope(queryKey, byId)) return queryKey.length === byId.length + 2;
  const [, workspace, , id] = queryKey.slice(keys.all.length);
  if (typeof workspace !== "string" || typeof id !== "string") return false;
  const detail = keys.detail(workspace, id);
  return queryKey.length === detail.length && queryKeyHasScope(queryKey, detail);
}

/** Changes the session in each cached read of its own. The catalogs have `patchCatalogRows`. */
export function patchSessionReads(
  client: QueryClient,
  computerId: ComputerId | undefined,
  change: (session: SessionPayload) => SessionPayload
): void {
  const { all } = sessionKeys.forComputer(computerId);
  for (const query of client.getQueryCache().findAll({ queryKey: all })) {
    if (!isSessionRead(query.queryKey, computerId)) continue;
    patchCachedQuery(client, query, data => change(data as SessionPayload));
  }
}
