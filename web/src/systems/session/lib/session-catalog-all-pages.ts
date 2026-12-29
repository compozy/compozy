/**
 * One read of a whole catalog, for a view that draws every session at the same time, such as the
 * map. A query with one cursor for each page would drop rows on a refetch, because the cursors
 * change. This read replaces all of its rows together.
 */
import { queryOptions, type Query } from "@tanstack/react-query";

import { isRemoteComputerId, LOCAL_COMPUTER_ID, type ComputerId } from "@/lib/computer-scope";
import { fetchSessionCatalogPage } from "../adapters/session-catalog-api";
import type { SessionListFilters, SessionPayload } from "../types";
import { SESSION_CATALOG_ALL_PAGES, sessionKeys } from "./query-keys";
import { recordCatalogChanges, takeCatalogChanges } from "./session-catalog-changes";
import {
  catalogPageForComputer,
  REMOTE_SESSION_REFETCH_MS,
  type OwnedCatalogPage,
} from "./session-catalog-options";
import { shareCatalogData } from "./session-catalog-sharing";
import { sessionListParentId } from "./session-hierarchy";
import { isLabeledCatalogQuery } from "./session-labeled-catalog-gate-keys";
import { normalizeSessionListFilters } from "./session-list-query";
import { remoteCatalogRefetchInterval } from "./session-remote-catalog-live";

/** The largest page that a daemon gives. */
const PAGE_ROWS = 100;
/** Finished sessions of one read. The rest is only a number. */
export const FINISHED_SESSION_LIMIT = 2_000;

/** Every column that is not `done`. A failed session is in `needs_you`. */
const OPEN_SESSIONS: SessionListFilters = {
  board_column: ["in_review", "needs_you", "waiting", "working"],
  // A session keeps its place in this order while the pages load, so no page misses it.
  sort: "created",
  skip_total: true,
};
const FINISHED_SESSIONS: SessionListFilters = {
  board_column: ["done"],
  sort: "last_activity",
  skip_total: false,
};

/** The sessions with the newest changes, of every column. */
const NEWEST_SESSIONS: SessionListFilters = { sort: "last_activity", skip_total: true };
/** More single reads than this cost as much as a whole read. */
const SINGLE_READ_LIMIT = 10;

export interface SessionCatalogAllPages extends OwnedCatalogPage {
  /** Finished sessions that match and that this read did not load. */
  finishedBeyondLimit: number;
  /** When the newest session of the last whole read started, in milliseconds. */
  newestStartMs: number;
}

type ReadPage = (part: SessionListFilters, cursor?: string) => Promise<OwnedCatalogPage>;

/** A session can finish between the two reads and be in both. The newer read has its state. */
function newestRows(open: readonly SessionPayload[], finished: readonly SessionPayload[]) {
  const known = new Set(finished.map(({ id }) => id));
  return [...open.filter(({ id }) => !known.has(id)), ...finished];
}

function newestStart(rows: readonly SessionPayload[]): number {
  return rows.reduce((newest, row) => Math.max(newest, Date.parse(row.created_at)), 0);
}

/** The value that `NEWEST_SESSIONS` sorts by. */
function activityMs(row: SessionPayload): number {
  return Date.parse(row.activity?.last_activity_at ?? row.updated_at);
}

/** Adds the leaders of the sessions, because the row of a leader sums up its family. */
function withLeaders(
  rows: readonly SessionPayload[],
  sessionIds: ReadonlySet<string>
): ReadonlySet<string> {
  const byId = new Map(rows.map(row => [row.id, row]));
  const wanted = new Set(sessionIds);
  // The loop also visits the IDs that it adds.
  for (const id of wanted) {
    const row = byId.get(id);
    const leader = row && sessionListParentId(row);
    if (leader && byId.has(leader)) wanted.add(leader);
  }
  return wanted;
}

/**
 * Reads only the sessions that changed. A session that the filters do not match now gives null.
 * The answer is undefined when these reads cannot tell what the view must show.
 */
async function readChangedRows(
  known: SessionCatalogAllPages,
  changedIds: ReadonlySet<string>,
  hidesAutomation: boolean,
  readPage: ReadPage
): Promise<ReadonlyMap<string, SessionPayload | null> | undefined> {
  const sessionIds = withLeaders(known.sessions, changedIds);
  const shown = new Set(known.sessions.map(({ id }) => id));
  const isOneShown = sessionIds.size === 1 && [...sessionIds].every(id => shown.has(id));
  const newest = isOneShown ? undefined : await readPage(NEWEST_SESSIONS);
  const newestRows = new Map(newest?.sessions.map(row => [row.id, row]));
  const others = [...sessionIds].filter(id => !newestRows.has(id));
  if (others.length > SINGLE_READ_LIMIT) return undefined;
  const singles = await Promise.all(
    others.map(async id => {
      // The search also finds the ID of a session.
      const { sessions } = await readPage({ q: id, skip_total: true });
      return [id, sessions.find(row => row.id === id) ?? null] as const;
    })
  );

  const changed = new Map<string, SessionPayload | null>();
  for (const id of sessionIds) {
    const row = newestRows.get(id);
    if (row) changed.set(id, row);
  }
  const oldest = newest?.sessions.at(-1);
  for (const [id, row] of singles) {
    if (row && !shown.has(id) && hidesAutomation) {
      // A search also finds the automation runs that the filters hide. The page of the newest
      // sessions does not have them.
      const isInPageRange =
        !newest?.page.has_more || !oldest || activityMs(row) >= activityMs(oldest);
      if (isInPageRange) continue;
      return undefined;
    }
    changed.set(id, row);
  }

  for (const [id, row] of changed) {
    if (row === null) {
      // The children of a session that goes can go with it.
      if (known.sessions.some(child => sessionListParentId(child) === id)) return undefined;
    } else if (!shown.has(id) && Date.parse(row.created_at) <= known.newestStartMs) {
      // An older session that comes back can bring its children.
      return undefined;
    }
  }
  return changed;
}

function withChangedRows(
  known: SessionCatalogAllPages,
  changed: ReadonlyMap<string, SessionPayload | null>
): SessionCatalogAllPages {
  const shown = new Set(known.sessions.map(({ id }) => id));
  const kept = known.sessions.flatMap(row => {
    const next = changed.get(row.id);
    if (next === null) return [];
    return [next ?? row];
  });
  const added = [...changed.values()].flatMap(row => (row && !shown.has(row.id) ? [row] : []));
  return { ...known, sessions: [...kept, ...added] };
}

/**
 * Every session that is not finished, that needs the owner or that failed, without a limit, and
 * the finished sessions with the newest activity up to `FINISHED_SESSION_LIMIT`. A page that fails
 * makes the query an error, and the query keeps the rows that it has. After events that name their
 * sessions, a read asks only for these sessions. `filters` must not have a board column, a sort or
 * a limit.
 */
export function sessionCatalogAllPagesOptions(
  filters: SessionListFilters = {},
  computerId: ComputerId = LOCAL_COMPUTER_ID
) {
  const normalized = normalizeSessionListFilters({ ...filters, limit: PAGE_ROWS });
  const remote = isRemoteComputerId(computerId);
  const queryKey = [
    ...sessionKeys.forComputer(computerId).catalogPage(normalized),
    SESSION_CATALOG_ALL_PAGES,
  ] as const;
  return queryOptions({
    queryKey,
    queryFn: async ({ client, signal }): Promise<SessionCatalogAllPages> => {
      const known = client.getQueryData<SessionCatalogAllPages>(queryKey);
      const query: Query | undefined = client.getQueryCache().find({ queryKey });
      const changes = query && takeCatalogChanges(query);
      const open: SessionPayload[] = [];
      const finished: SessionPayload[] = [];
      let head: OwnedCatalogPage | undefined;

      const readPage: ReadPage = async (part, cursor) => {
        const request = { ...normalized, ...part, ...(cursor ? { cursor } : {}) };
        const page = remote
          ? await fetchSessionCatalogPage(request, signal, computerId)
          : await fetchSessionCatalogPage(request, signal);
        return remote ? catalogPageForComputer(page, computerId) : page;
      };
      /** Adds all pages of one part to `rows` and gives the first page. */
      const readPart = async (
        part: SessionListFilters,
        rows: SessionPayload[],
        limit: number
      ): Promise<OwnedCatalogPage> => {
        const first = await readPage(part);
        head ??= first;
        rows.push(...first.sessions);
        let { page } = first;
        while (page.has_more && page.next_cursor && rows.length < limit) {
          const next = await readPage({ ...part, skip_total: true }, page.next_cursor);
          rows.push(...next.sessions);
          page = next.page;
        }
        return first;
      };
      /** Only a first read shows a part. A later one keeps the old rows until it is complete. */
      const showPart = () => {
        if (!head || known !== undefined || signal.aborted) return;
        const sessions = newestRows(open, finished);
        client.setQueryData<SessionCatalogAllPages>(queryKey, {
          ...head,
          sessions,
          finishedBeyondLimit: 0,
          newestStartMs: newestStart(sessions),
        });
      };

      let readsWhole = true;
      try {
        if (known && changes && !changes.whole && !isLabeledCatalogQuery(normalized)) {
          readsWhole = false;
          const { sessionIds } = changes;
          const hidesAutomation = normalized.exclude_automation === true;
          const changed = await readChangedRows(known, sessionIds, hidesAutomation, readPage);
          signal.throwIfAborted();
          if (changed) return withChangedRows(client.getQueryData(queryKey) ?? known, changed);
          readsWhole = true;
        }
        await readPart(OPEN_SESSIONS, open, Infinity);
        showPart();
        const first = await readPart(FINISHED_SESSIONS, finished, FINISHED_SESSION_LIMIT);
        signal.throwIfAborted();
        const sessions = newestRows(open, finished);
        return {
          ...first,
          sessions,
          finishedBeyondLimit: Math.max(0, (first.page.total ?? 0) - finished.length),
          newestStartMs: newestStart(sessions),
        };
      } catch (error) {
        const sessionIds = changes?.sessionIds ?? new Set<string>();
        if (query) recordCatalogChanges(query, { whole: readsWhole, sessionIds });
        showPart();
        throw error;
      }
    },
    structuralSharing: shareCatalogData,
    staleTime: 5_000,
    ...(remote
      ? { refetchInterval: remoteCatalogRefetchInterval(computerId, REMOTE_SESSION_REFETCH_MS) }
      : {}),
    refetchOnWindowFocus: false,
    retry: false,
  });
}
