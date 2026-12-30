/**
 * Puts the confirmed result of an action in the cached catalogs. The reread that follows can take
 * seconds, and a catalog that no view shows is not read again until it mounts.
 */
import { hashKey, type Query, type QueryClient, type QueryKey } from "@tanstack/react-query";

import type { ComputerId } from "@/lib/computer-scope";

import type { SessionFacetsResponse, SessionListFilters, SessionPayload } from "../types";
import { sessionKeys } from "./query-keys";
import { sessionFacetsOptions } from "./session-catalog-options";
import { addCatalogRows, catalogRows, mapCatalogRows } from "./session-catalog-sharing";
import { sessionListParentId } from "./session-hierarchy";
import { sessionIsInLater } from "./session-later";
import { queryKeyHasScope } from "./session-query-policy";

type BoardColumn = SessionPayload["board_column"];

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

/** A read without this filter excludes the archived sessions, or the ones in Later. */
const isListed = (filter: "include" | "exclude" | "only" | undefined, member: boolean) =>
  filter === "include" || member === (filter === "only");

/** Whether the new column of the row is outside a read with these filters. */
const leavesColumn = (
  { board_column: columns }: SessionListFilters,
  row: SessionPayload,
  next: SessionPayload
): boolean =>
  next.board_column !== row.board_column &&
  Boolean(columns?.length) &&
  !columns?.includes(next.board_column);

/** Whether the archive or Later takes the row out of a read with these filters. */
function leavesShelf(
  { archive, later }: SessionListFilters,
  row: SessionPayload,
  next: SessionPayload
): boolean {
  const archived = Boolean(next.archived_at);
  if (archived !== Boolean(row.archived_at) && !isListed(archive, archived)) return true;
  const parked = sessionIsInLater(next);
  return parked !== sessionIsInLater(row) && !isListed(later, parked);
}

/** A read of its own for a page after the first one of a list. */
const isLaterPage = (queryKey: QueryKey) => String(queryKey.at(-1)).startsWith("cursor:");

/** The rows that a change took out of the columns of each board. */
class ColumnMoves {
  private readonly boards = new Map<string, Map<string, SessionPayload>>();
  private readonly counts = new Map<
    string,
    { key: QueryKey; moves: Map<string, readonly [BoardColumn, BoardColumn]> }
  >();

  constructor(private readonly computerId: ComputerId | undefined) {}

  /** The columns of one board are reads that differ only in the column, or in the page of it. */
  private boardOf(queryKey: QueryKey, filters: SessionListFilters): string {
    const scope = queryKey.slice(0, queryKey.indexOf(filters));
    // Only the first page asks for the total.
    return hashKey([...scope, { ...filters, board_column: undefined, skip_total: undefined }]);
  }

  add(queryKey: QueryKey, filters: SessionListFilters, row: SessionPayload, next: SessionPayload) {
    const board = this.boardOf(queryKey, filters);
    this.boards.set(board, (this.boards.get(board) ?? new Map()).set(row.id, next));
    const key = sessionFacetsOptions(filters, this.computerId).queryKey;
    const count = this.counts.get(hashKey(key)) ?? { key, moves: new Map() };
    count.moves.set(row.id, [row.board_column, next.board_column]);
    this.counts.set(hashKey(key), count);
  }

  /** Puts each row in its new column, so the card does not leave the board until a reread. */
  settle(client: QueryClient): void {
    if (this.boards.size === 0) return;
    for (const query of catalogQueries(client, this.computerId)) {
      const filters = catalogQueryFilters(query.queryKey);
      if (!filters?.board_column?.length || isLaterPage(query.queryKey)) continue;
      const moved = this.boards.get(this.boardOf(query.queryKey, filters));
      const columns = new Set<string>(filters.board_column);
      const rows = [...(moved?.values() ?? [])].filter(row => columns.has(row.board_column));
      if (rows.length === 0) continue;
      patchCachedQuery(client, query, data => addCatalogRows(data, "sessions", rows));
    }
    for (const { key, moves } of this.counts.values()) {
      const query = client.getQueryCache().find({ queryKey: key, exact: true });
      if (!query) continue;
      patchCachedQuery(client, query, data => {
        const { facets, ...rest } = data as SessionFacetsResponse;
        const board = { ...facets.board };
        for (const [from, to] of moves.values()) {
          board[from] = Math.max(0, board[from] - 1);
          board[to] += 1;
        }
        return { ...rest, facets: { ...facets, board } };
      });
    }
  }
}

/**
 * Changes the rows of one computer in each cached catalog, also in the ones that no view shows. A
 * row leaves a read when the change moves it outside the filters of that read, and joins the read
 * of its new board column. A search includes the archive and Later, so its row stays with the
 * change. Null removes the row from every read.
 */
export function patchCatalogRows(
  client: QueryClient,
  computerId: ComputerId | undefined,
  change: (row: SessionPayload) => SessionPayload | null
): void {
  const moves = new ColumnMoves(computerId);
  for (const query of catalogQueries(client, computerId)) {
    const filters = catalogQueryFilters(query.queryKey) ?? {};
    patchCachedQuery(client, query, data => {
      const shelved = new Map<string, SessionPayload>();
      const changed = mapCatalogRows(data, row => {
        const next = change(row);
        if (next === null) return null;
        if (leavesShelf(filters, row, next)) {
          shelved.set(row.id, next);
          return null;
        }
        if (!leavesColumn(filters, row, next)) return next;
        moves.add(query.queryKey, filters, row, next);
        return null;
      });
      if (shelved.size === 0 || filters.ancestor_scope !== "thread") return changed;
      // This read keeps a parent outside its filters while it still lists a child of that parent.
      const parents = new Set(catalogRows(changed).map(sessionListParentId));
      const held = [...shelved.values()].filter(({ id }) => parents.has(id));
      return addCatalogRows(changed, "ancestors", held);
    });
  }
  moves.settle(client);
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

/**
 * Stops the reads of these sessions that started before a confirmed change, because they can still
 * answer with the old state. A first load has no state to keep, so it runs on. The caller must
 * reread the same sessions.
 */
export function cancelSessionReads(
  client: QueryClient,
  computerId: ComputerId | undefined,
  sessionIds: ReadonlySet<string>
): Promise<void> {
  const { all } = sessionKeys.forComputer(computerId);
  return client.cancelQueries({
    queryKey: all,
    predicate: ({ queryKey, state }) => {
      const session = state.data as SessionPayload | undefined;
      return (
        session !== undefined && isSessionRead(queryKey, computerId) && sessionIds.has(session.id)
      );
    },
  });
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
