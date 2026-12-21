import { replaceEqualDeep } from "@tanstack/react-query";

import type { SessionPayload } from "../types";

interface CatalogPage {
  sessions: SessionPayload[];
  ancestors?: SessionPayload[];
}

interface CatalogData {
  pages: CatalogPage[];
  pageParams: unknown[];
}

type KnownRows = ReadonlyMap<string, SessionPayload>;

function isCatalogPage(value: unknown): value is CatalogPage {
  return (
    typeof value === "object" &&
    value !== null &&
    Array.isArray((value as Partial<CatalogPage>).sessions)
  );
}

function isCatalogData(value: unknown): value is CatalogData {
  return (
    typeof value === "object" &&
    value !== null &&
    Array.isArray((value as Partial<CatalogData>).pages) &&
    Array.isArray((value as Partial<CatalogData>).pageParams) &&
    (value as CatalogData).pages.every(isCatalogPage)
  );
}

function knownRows(pages: readonly CatalogPage[]): KnownRows {
  const rows = new Map<string, SessionPayload>();
  for (const page of pages) {
    for (const row of page.ancestors ?? []) rows.set(row.id, row);
  }
  for (const page of pages) {
    for (const row of page.sessions) rows.set(row.id, row);
  }
  return rows;
}

/** The previous array when every item is the same object, otherwise the next one. */
function sharedItems<T>(previous: readonly T[] | undefined, next: T[]): T[] {
  return previous?.length === next.length && previous.every((item, index) => item === next[index])
    ? (previous as T[])
    : next;
}

function shareRows(
  previous: readonly SessionPayload[] | undefined,
  next: readonly SessionPayload[],
  known: KnownRows
): SessionPayload[] {
  const rows = next.map(row => {
    const former = known.get(row.id);
    return former === undefined ? row : replaceEqualDeep(former, row);
  });
  return sharedItems(previous, rows);
}

function pageFields(page: CatalogPage) {
  const { sessions: _sessions, ancestors: _ancestors, ...fields } = page;
  return fields;
}

function sharePage(
  previous: CatalogPage | undefined,
  next: CatalogPage,
  known: KnownRows
): CatalogPage {
  if (previous === next) return next;
  const sessions = shareRows(previous?.sessions, next.sessions, known);
  const ancestors = next.ancestors && shareRows(previous?.ancestors, next.ancestors, known);
  const previousFields = previous && pageFields(previous);
  const fields = replaceEqualDeep(previousFields, pageFields(next));
  if (
    previous &&
    fields === previousFields &&
    sessions === previous.sessions &&
    ancestors === previous.ancestors
  ) {
    return previous;
  }
  return { ...fields, sessions, ...(ancestors && { ancestors }) };
}

/**
 * Structural sharing for the session catalog, keyed by session id instead of array position.
 *
 * The catalog is ordered by activity, so one session that moves up shifts every row above its old
 * place. TanStack's positional `replaceEqualDeep` compares each shifted row with its former
 * neighbour and copies it, so one moved session re-rendered all of them. Matching by id keeps an
 * unchanged row the same object wherever it moves.
 */
export function shareCatalogData(previous: unknown, next: unknown): unknown {
  if (isCatalogPage(previous) && isCatalogPage(next)) {
    return sharePage(previous, next, knownRows([previous]));
  }
  if (!isCatalogData(previous) || !isCatalogData(next)) return replaceEqualDeep(previous, next);
  const known = knownRows(previous.pages);
  const pages = sharedItems(
    previous.pages,
    next.pages.map((page, index) => sharePage(previous.pages[index], page, known))
  );
  const pageParams = replaceEqualDeep(previous.pageParams, next.pageParams);
  return pages === previous.pages && pageParams === previous.pageParams
    ? previous
    : { pages, pageParams };
}
