import type { SessionCatalogPageResponse, SessionPayload } from "../types";
import { sessionListParentId } from "./session-hierarchy";
import { sessionComputerOf, sessionRowKey, sessionRowKeyFor } from "./session-row-ref";

/** Insert each missing ancestor at its first visible descendant. Ranked rows keep their order. */
export function withCatalogAncestors<Row>(
  ranked: Row[],
  context: readonly Row[],
  sessionOf: (row: Row) => SessionPayload
): Row[] {
  if (context.length === 0 || ranked.length === 0) return ranked;
  const placed = new Set(ranked.map(row => sessionRowKeyFor(sessionOf(row))));
  const ancestors = new Map(context.map(row => [sessionRowKeyFor(sessionOf(row)), row]));
  const rows: Row[] = [];
  const insertAncestors = (session: SessionPayload) => {
    const id = sessionListParentId(session);
    if (id === "") return;
    const key = sessionRowKey({ computerId: sessionComputerOf(session), sessionId: id });
    const parent = ancestors.get(key);
    if (!parent || placed.has(key)) return;
    placed.add(key);
    insertAncestors(sessionOf(parent));
    rows.push(parent);
  };
  for (const row of ranked) {
    insertAncestors(sessionOf(row));
    rows.push(row);
  }
  return rows;
}

type CatalogRows = Pick<SessionCatalogPageResponse, "sessions" | "ancestors">;

const pageRows = new WeakMap<CatalogRows, SessionPayload[]>();

export function sessionCatalogPageRows(page: CatalogRows | undefined): SessionPayload[] {
  if (!page) return [];
  if (!page.ancestors?.length) return page.sessions;
  const cached = pageRows.get(page);
  if (cached) return cached;
  const rows = withCatalogAncestors(page.sessions, page.ancestors, row => row);
  pageRows.set(page, rows);
  return rows;
}
