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
import {
  recordCatalogChanges,
  takeCatalogChanges,
  type CatalogChanges,
} from "./session-catalog-changes";
import {
  catalogPageForComputer,
  REMOTE_SESSION_REFETCH_MS,
  type OwnedCatalogPage,
} from "./session-catalog-options";
import { shareCatalogData } from "./session-catalog-sharing";
import { sessionListParentId } from "./session-hierarchy";
import { isLabeledCatalogQuery } from "./session-labeled-catalog-gate-keys";
import { normalizeSessionListFilters } from "./session-list-query";
import {
  isRemoteCatalogLive,
  remoteCatalogLiveStore,
  remoteCatalogRefetchInterval,
} from "./session-remote-catalog-live";

/** The largest page that a daemon gives. */
const PAGE_ROWS = 100;
/** Finished sessions that a view shows for one computer. The rest is only a number. */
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
  /** Finished sessions that match and that are not in `sessions`. */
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
export function activityMs(row: SessionPayload): number {
  return Date.parse(row.activity?.last_activity_at ?? row.updated_at);
}

/** A failed or waiting session is not finished. */
export function isFinishedSession(row: SessionPayload): boolean {
  return row.board_column === "done";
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

interface ChangedRowsRead {
  hidesAutomation: boolean;
  /** Requests that this read can send. The rest of the changes waits for the next read. */
  requestLimit: number;
  readPage: ReadPage;
}

interface ChangedRows {
  /** A session that the filters do not match now has null. */
  rows: ReadonlyMap<string, SessionPayload | null>;
  /** The changes that this read had no request for. */
  unread?: CatalogChanges;
}

/** True when the rows that stay cannot tell what the view must show. */
function needsWholeRead(
  known: SessionCatalogAllPages,
  shown: ReadonlySet<string>,
  rows: ReadonlyMap<string, SessionPayload | null>
): boolean {
  for (const [id, row] of rows) {
    if (row === null) {
      // The children of a session that goes can go with it.
      if (known.sessions.some(child => sessionListParentId(child) === id)) return true;
      // One of the finished sessions that are only a number can be the one that goes.
      if (!shown.has(id) && known.finishedBeyondLimit > 0) return true;
    } else if (!shown.has(id) && Date.parse(row.created_at) <= known.newestStartMs) {
      // An older session that comes back can bring its children.
      return true;
    }
  }
  if (known.finishedBeyondLimit === 0) return false;
  // A finished session that is only a number must take the place of the one that goes.
  const finished = withChangedRows(known, rows).sessions.filter(isFinishedSession);
  return finished.length < FINISHED_SESSION_LIMIT;
}

/** Reads each session with its own request. Undefined when an answer is not sure. */
async function readSingleRows(
  wanted: readonly (readonly [string, number])[],
  shown: ReadonlySet<string>,
  { hidesAutomation, readPage }: ChangedRowsRead
): Promise<ReadonlyMap<string, SessionPayload | null> | undefined> {
  const answers = await Promise.all(
    wanted.map(async ([id, newestPageEndMs]) => {
      // The search also finds the ID of a session.
      const { sessions, page } = await readPage({ q: id, skip_total: true });
      const row = sessions.find(session => session.id === id) ?? null;
      return { id, newestPageEndMs, row, hasMore: page.has_more };
    })
  );
  const rows = new Map<string, SessionPayload | null>();
  for (const { id, newestPageEndMs, row, hasMore } of answers) {
    // Titles can contain the ID too. The session can be on a later page, so it is not gone.
    if (!row && hasMore) return undefined;
    if (row && !shown.has(id) && hidesAutomation) {
      // A search also finds the automation runs that the filters hide. The page of the newest
      // sessions does not have them.
      if (activityMs(row) >= newestPageEndMs) continue;
      return undefined;
    }
    rows.set(id, row);
  }
  return rows;
}

/**
 * Reads only the sessions that changed. The answer is undefined when these reads cannot tell what
 * the view must show.
 */
async function readChangedRows(
  known: SessionCatalogAllPages,
  changes: CatalogChanges,
  read: ChangedRowsRead
): Promise<ChangedRows | undefined> {
  const shown = new Set(known.sessions.map(({ id }) => id));
  const rows = new Map<string, SessionPayload | null>();
  const older = new Map(changes.older);
  let named = withLeaders(known.sessions, changes.sessionIds);
  const [first] = named;
  if (first !== undefined && named.size === 1 && shown.has(first)) {
    // One session that the view shows does not need the page of the newest sessions.
    older.set(first, 0);
    named = new Set();
  }
  let requests = read.requestLimit;
  const isOlderTurn = older.size > 0 && changes.olderFirst === true && requests === 1;
  const readsNewest = named.size > 0 && !isOlderTurn;
  if (readsNewest) {
    const { sessions, page } = await read.readPage(NEWEST_SESSIONS);
    requests -= 1;
    const newest = new Map(sessions.map(row => [row.id, row]));
    const last = sessions.at(-1);
    for (const id of new Set([...named, ...older.keys()])) {
      const row = newest.get(id);
      if (!row && page.has_more) {
        older.set(id, last ? activityMs(last) : 0);
        continue;
      }
      older.delete(id);
      // A page without a next one has every session, so an absent session does not match now.
      if (row || shown.has(id)) rows.set(id, row ?? null);
    }
    named = new Set();
  }
  if (older.size > SINGLE_READ_LIMIT) return undefined;

  const wanted = [...older].slice(0, requests);
  const singles = await readSingleRows(wanted, shown, read);
  if (!singles) return undefined;
  for (const [id] of wanted) older.delete(id);
  for (const [id, row] of singles) rows.set(id, row);
  if (needsWholeRead(known, shown, rows)) return undefined;
  if (named.size === 0 && older.size === 0) return { rows };
  return { rows, unread: { whole: false, sessionIds: named, older, olderFirst: readsNewest } };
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
 * sessions, a read asks only for these sessions. While the stream of a linked computer wakes this
 * query, such a read sends one request, and the stream wakes the query again for the rest.
 * `filters` must not have a board column, a sort or a limit.
 */
export function sessionCatalogAllPagesOptions(
  filters: SessionListFilters = {},
  computerId: ComputerId = LOCAL_COMPUTER_ID
) {
  const normalized = normalizeSessionListFilters({ ...filters, limit: PAGE_ROWS });
  const remote = isRemoteComputerId(computerId);
  // The read of one session uses the search, and a label filter needs the revision of its catalog.
  const readsOnlyWhole = isLabeledCatalogQuery(normalized) || Boolean(normalized.q);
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
        if (known && changes && !changes.whole && !readsOnlyWhole) {
          readsWhole = false;
          const { sources } = remoteCatalogLiveStore.getSnapshot().context;
          const changed = await readChangedRows(known, changes, {
            hidesAutomation: normalized.exclude_automation === true,
            requestLimit: remote && isRemoteCatalogLive(sources, computerId) ? 1 : Infinity,
            readPage,
          });
          signal.throwIfAborted();
          if (changed) {
            if (query && changed.unread) recordCatalogChanges(query, changed.unread);
            return withChangedRows(client.getQueryData(queryKey) ?? known, changed.rows);
          }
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
        if (query) recordCatalogChanges(query, { ...changes, whole: readsWhole, sessionIds });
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
