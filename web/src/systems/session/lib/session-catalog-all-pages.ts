/**
 * One read of a whole catalog, for a view that draws every session at the same time, such as the
 * map. A query with one cursor for each page would drop rows on a refetch, because the cursors
 * change. This read replaces all of its rows together.
 */
import { queryOptions } from "@tanstack/react-query";

import { isRemoteComputerId, LOCAL_COMPUTER_ID, type ComputerId } from "@/lib/computer-scope";
import { fetchSessionCatalogPage } from "../adapters/session-catalog-api";
import type { SessionListFilters, SessionPayload } from "../types";
import { SESSION_CATALOG_ALL_PAGES, sessionKeys } from "./query-keys";
import {
  catalogPageForComputer,
  REMOTE_SESSION_REFETCH_MS,
  type OwnedCatalogPage,
} from "./session-catalog-options";
import { shareCatalogData } from "./session-catalog-sharing";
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

export interface SessionCatalogAllPages extends OwnedCatalogPage {
  /** Finished sessions that match and that this read did not load. */
  finishedBeyondLimit: number;
}

/** A session can finish between the two reads and be in both. The newer read has its state. */
function newestRows(open: readonly SessionPayload[], finished: readonly SessionPayload[]) {
  const known = new Set(finished.map(({ id }) => id));
  return [...open.filter(({ id }) => !known.has(id)), ...finished];
}

/**
 * Every session that is not finished, that needs the owner or that failed, without a limit, and
 * the finished sessions with the newest activity up to `FINISHED_SESSION_LIMIT`. A page that fails
 * makes the query an error, and the query keeps the rows that it has. `filters` must not have a
 * board column, a sort or a limit.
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
      const isFirstRead = client.getQueryData(queryKey) === undefined;
      const open: SessionPayload[] = [];
      const finished: SessionPayload[] = [];
      let head: OwnedCatalogPage | undefined;

      const readPage = async (part: SessionListFilters, cursor?: string) => {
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
        if (!head || !isFirstRead || signal.aborted) return;
        client.setQueryData<SessionCatalogAllPages>(queryKey, {
          ...head,
          sessions: newestRows(open, finished),
          finishedBeyondLimit: 0,
        });
      };

      try {
        await readPart(OPEN_SESSIONS, open, Infinity);
        showPart();
        const first = await readPart(FINISHED_SESSIONS, finished, FINISHED_SESSION_LIMIT);
        return {
          ...first,
          sessions: newestRows(open, finished),
          finishedBeyondLimit: Math.max(0, (first.page.total ?? 0) - finished.length),
        };
      } catch (error) {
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
