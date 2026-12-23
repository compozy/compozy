import { infiniteQueryOptions, queryOptions } from "@tanstack/react-query";

import { fetchCase, fetchCases, type CasesQuery } from "../adapters/cases-api";
import {
  fetchQuietCheckIns,
  fetchQuietRows,
  type QuietReadQuery,
  type QuietRowsQuery,
} from "../adapters/quiet-api";
import { periodStart, stageOf, type CaseListSearch } from "./case-search";

const PAGE = 100;

export const caseKeys = {
  all: ["cases"] as const,
  lists: () => [...caseKeys.all, "list"] as const,
  list: (query: Omit<CasesQuery, "cursor">) => [...caseKeys.lists(), query] as const,
  count: (query: Omit<CasesQuery, "cursor">) => [...caseKeys.all, "count", query] as const,
  detail: (id: string) => [...caseKeys.all, "detail", id] as const,
  session: (sessionId: string) => [...caseKeys.all, "session", sessionId] as const,
  quiet: () => [...caseKeys.all, "quiet"] as const,
  quietRead: (query: QuietReadQuery) => [...caseKeys.quiet(), "read", query] as const,
  quietRows: (instanceId: string, query: QuietRowsQuery) =>
    [...caseKeys.quiet(), "rows", instanceId, query] as const,
};

/** The read query of a list address. `now` is the minute that a period counts back from. */
export function casesQuery(search: CaseListSearch, now: number): Omit<CasesQuery, "cursor"> {
  return {
    ...(search.q ? { q: search.q } : {}),
    ...(search.state ? { state: search.state } : {}),
    ...(search.source ? { source: search.source } : {}),
    ...(search.agent ? { agent: search.agent } : {}),
    ...(search.project ? { workspace_ids: search.project } : {}),
    ...(search.session ? { session_id: search.session } : {}),
    ...(search.period ? { since: periodStart(search.period, now) } : {}),
    stage: stageOf(search),
    limit: PAGE,
  };
}

/** Pages of one query. The cursor holds the daemon's snapshot, so order stays between pages. */
export function casesListOptions(query: Omit<CasesQuery, "cursor">) {
  return infiniteQueryOptions({
    queryKey: caseKeys.list(query),
    queryFn: ({ pageParam, signal }) =>
      fetchCases({ ...query, ...(pageParam ? { cursor: pageParam } : {}) }, signal),
    initialPageParam: "",
    getNextPageParam: page => page.next_cursor || undefined,
    staleTime: 15_000,
    retry: false,
  });
}

/** Only the totals of a query, for a link that says how many cases it opens. */
export function casesCountOptions(query: Omit<CasesQuery, "cursor" | "limit">) {
  const counted = { ...query, limit: 1 };
  return queryOptions({
    queryKey: caseKeys.count(counted),
    queryFn: ({ signal }) => fetchCases(counted, signal),
    staleTime: 30_000,
    retry: false,
  });
}

/** The cases one session worked on. Two rows tell one case from several; the total says how many. */
export function sessionCasesOptions(sessionId: string) {
  const query = { session_id: sessionId, stage: "all", limit: 2 } as const;
  return queryOptions({
    queryKey: caseKeys.session(sessionId),
    queryFn: ({ signal }) => fetchCases(query, signal),
    staleTime: 30_000,
    retry: false,
  });
}

export function caseOptions(id: string, attemptId?: string) {
  return queryOptions({
    queryKey: caseKeys.detail(id),
    queryFn: ({ signal }) => fetchCase(id, attemptId, signal),
    staleTime: 5_000,
    // An absent or denied case stays so: no read again until the reader asks.
    retryOnMount: false,
    retry: false,
  });
}

export const QUIET_PAGE = 72;

export function quietReadOptions(query: QuietReadQuery) {
  return queryOptions({
    queryKey: caseKeys.quietRead(query),
    queryFn: ({ signal }) => fetchQuietCheckIns(query, signal),
    staleTime: 30_000,
    retry: false,
  });
}

export function quietRowsOptions(
  instanceId: string,
  query: Omit<QuietRowsQuery, "cursor" | "limit">
) {
  const paged = { ...query, limit: QUIET_PAGE };
  return infiniteQueryOptions({
    queryKey: caseKeys.quietRows(instanceId, paged),
    queryFn: ({ pageParam, signal }) =>
      fetchQuietRows(instanceId, { ...paged, ...(pageParam ? { cursor: pageParam } : {}) }, signal),
    initialPageParam: "",
    getNextPageParam: page => page.next_cursor || undefined,
    staleTime: 30_000,
    retry: false,
  });
}
