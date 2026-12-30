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
 * neighbour and copies it, so one moved session replaced all of them. Matching by id keeps an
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

// Progress keeps the page's rank and its label projection until the next catalog read.
function progressRow(
  previous: SessionPayload,
  fresh: SessionPayload,
  health: boolean
): SessionPayload {
  const next: SessionPayload = {
    ...fresh,
    catalogOrder: previous.catalogOrder ?? {
      updatedAt: previous.updated_at,
      activityAt: previous.activity?.last_activity_at,
      healthAt: previous.health?.last_activity_at,
    },
    label_root_id: previous.label_root_id,
    label_revision: previous.label_revision,
    session_labels: previous.session_labels,
    label_sort_key: previous.label_sort_key,
    label_last_activity_at: previous.label_last_activity_at,
  };
  if (!health && next.health) {
    delete next.health;
    next.badge = previous.badge;
    next.board_column = previous.board_column;
    next.waiting_on = previous.waiting_on;
  }
  return next;
}

/** Changes the rows of one catalog read, ancestors included. Null removes a row. */
export function mapCatalogRows(
  data: unknown,
  change: (row: SessionPayload) => SessionPayload | null
): unknown {
  const update = (rows: SessionPayload[]) =>
    sharedItems(
      rows,
      rows.flatMap(row => change(row) ?? [])
    );
  const page = (current: CatalogPage) => {
    const sessions = update(current.sessions);
    const ancestors = current.ancestors && update(current.ancestors);
    return sessions === current.sessions && ancestors === current.ancestors
      ? current
      : { ...current, sessions, ...(ancestors && { ancestors }) };
  };
  if (isCatalogData(data)) {
    const pages = sharedItems(data.pages, data.pages.map(page));
    return pages === data.pages ? data : { ...data, pages };
  }
  return isCatalogPage(data) ? page(data) : data;
}

/** Adds the rows that a catalog read does not have yet to its first page. */
export function addCatalogRows(
  data: unknown,
  field: "sessions" | "ancestors",
  rows: readonly SessionPayload[]
): unknown {
  const known = new Set(catalogRows(data).map(({ id }) => id));
  const added = rows.filter(({ id }) => !known.has(id));
  if (added.length === 0) return data;
  const withRows = (page: CatalogPage): CatalogPage => ({
    ...page,
    [field]: [...added, ...(page[field] ?? [])],
  });
  if (!isCatalogData(data)) return isCatalogPage(data) ? withRows(data) : data;
  const [first, ...rest] = data.pages;
  return first ? { ...data, pages: [withRows(first), ...rest] } : data;
}

/** The sessions of one catalog read, ancestors included. */
export function catalogRows(data: unknown): SessionPayload[] {
  if (!isCatalogData(data) && !isCatalogPage(data)) return [];
  const pages = isCatalogData(data) ? data.pages : [data];
  return pages.flatMap(page => [...page.sessions, ...(page.ancestors ?? [])]);
}

export function updateCatalogRows(
  data: unknown,
  replacements: ReadonlyMap<string, SessionPayload>,
  health: boolean
): unknown {
  return mapCatalogRows(data, row => {
    const fresh = replacements.get(row.id);
    return fresh ? progressRow(row, fresh, health) : row;
  });
}
