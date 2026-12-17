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

const EMPTY_CATALOG_ROWS: SessionPayload[] = [];
const contextRows = new WeakMap<SessionPayload, SessionPayload>();
const pageRows = new WeakMap<CatalogRows, SessionPayload[]>();
const pagesRows = new WeakMap<readonly CatalogRows[], SessionPayload[]>();

/** An ancestor row read only to hold rows of the list: the row view draws it as context. */
export function asListContext(session: SessionPayload): SessionPayload {
  if (session.listContext) return session;
  // Together merges pages on each render. Selection compares individual rows by reference.
  const cached = contextRows.get(session);
  if (cached) return cached;
  const row: SessionPayload = { ...session, listContext: true };
  contextRows.set(session, row);
  return row;
}

export function sessionCatalogPageRows(page: CatalogRows | undefined): SessionPayload[] {
  if (!page) return EMPTY_CATALOG_ROWS;
  if (!page.ancestors?.length) return page.sessions;
  const cached = pageRows.get(page);
  if (cached) return cached;
  const rows = withCatalogAncestors(page.sessions, page.ancestors.map(asListContext), row => row);
  pageRows.set(page, rows);
  return rows;
}

/**
 * Flatten accumulated catalog pages in order without duplicating rows across
 * pages. Keeping the first seen entry preserves an ancestor's place in earlier
 * pages when its own ranked row or later children arrive on subsequent pages.
 */
export function sessionCatalogPagesRows(
  pages: readonly CatalogRows[] | undefined
): SessionPayload[] {
  if (!pages?.length) return EMPTY_CATALOG_ROWS;
  if (pages.length === 1) return sessionCatalogPageRows(pages[0]);
  const cached = pagesRows.get(pages);
  if (cached) return cached;
  // A row listed on any page is no context row, even where an earlier page read it as an ancestor.
  const listed = new Map<string, SessionPayload>();
  for (const page of pages) {
    for (const row of page.sessions) listed.set(sessionRowKeyFor(row), row);
  }
  const rows: SessionPayload[] = [];
  const seen = new Set<string>();
  for (const page of pages) {
    for (const row of sessionCatalogPageRows(page)) {
      const key = sessionRowKeyFor(row);
      if (seen.has(key)) continue;
      seen.add(key);
      rows.push(row.listContext ? (listed.get(key) ?? row) : row);
    }
  }
  pagesRows.set(pages, rows);
  return rows;
}
