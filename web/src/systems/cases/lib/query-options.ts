import { infiniteQueryOptions, keepPreviousData, queryOptions } from "@tanstack/react-query";

import { fetchCase, fetchCaseEvents, fetchCases, type CasesQuery } from "../adapters/cases-api";
import {
  fetchQuietCheckIns,
  fetchQuietRows,
  type QuietReadQuery,
  type QuietRowsQuery,
} from "../adapters/quiet-api";
import { fetchStepPages, type WantedPages } from "./case-pages";
import { periodStart, stageOf, type CaseListSearch } from "./case-search";

const PAGE = 100;

export const caseKeys = {
  all: ["cases"] as const,
  lists: () => [...caseKeys.all, "list"] as const,
  list: (query: Omit<CasesQuery, "cursor">) => [...caseKeys.lists(), query] as const,
  count: (query: Omit<CasesQuery, "cursor">) => [...caseKeys.all, "count", query] as const,
  newer: () => [...caseKeys.all, "newer"] as const,
  details: () => [...caseKeys.all, "detail"] as const,
  detail: (id: string) => [...caseKeys.details(), id] as const,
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
    // A read that nobody asked for would reorder the rows under the reader.
    refetchOnWindowFocus: false,
    refetchOnReconnect: false,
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

/** How many cases of a query changed after the rows on screen were read. The daemon counts. */
export function casesNewerOptions(query: Omit<CasesQuery, "cursor">, after: string) {
  const since = query.since && query.since > after ? query.since : after;
  const newer = { ...query, since, limit: 1 };
  return queryOptions({
    queryKey: [...caseKeys.newer(), newer] as const,
    queryFn: ({ signal }) => fetchCases(newer, signal),
    retry: false,
  });
}

/** An attempt that no loaded page holds, read through the detail that brings it along. */
export function caseSelectedOptions(id: string, attemptId: string) {
  return queryOptions({
    queryKey: [...caseKeys.detail(id), "selected", attemptId] as const,
    queryFn: ({ signal }) => fetchCase(id, attemptId, signal),
    staleTime: 5_000,
    retry: false,
  });
}

/** The pages that the reader asked for. A change reads them again from the first cursor. */
export function caseAttemptsOptions(id: string, wanted: WantedPages, attemptId?: string) {
  return queryOptions({
    queryKey: [...caseKeys.detail(id), "attempts", wanted] as const,
    queryFn: ({ signal }) => fetchStepPages(id, wanted, attemptId, signal),
    enabled: Object.keys(wanted).length > 0,
    placeholderData: keepPreviousData,
    staleTime: 5_000,
    retry: false,
  });
}

export const EVENTS_PAGE = 50;

/** The events of a case from the oldest one, page by page. */
export function caseEventsOptions(id: string, kinds: readonly string[]) {
  const query = { ...(kinds.length > 0 ? { kind: [...kinds] } : {}), limit: EVENTS_PAGE };
  return infiniteQueryOptions({
    queryKey: [...caseKeys.detail(id), "events", query] as const,
    queryFn: ({ pageParam, signal }) =>
      fetchCaseEvents(id, { ...query, ...(pageParam ? { cursor: pageParam } : {}) }, signal),
    initialPageParam: "",
    getNextPageParam: page => page.next_cursor || undefined,
    staleTime: 5_000,
    retry: false,
  });
}

/** The newest page, so the end of a long case is in sight before the middle is loaded. */
export function caseEventsEndOptions(id: string, kinds: readonly string[]) {
  const query = {
    ...(kinds.length > 0 ? { kind: [...kinds] } : {}),
    from: "end" as const,
    limit: EVENTS_PAGE,
  };
  return queryOptions({
    queryKey: [...caseKeys.detail(id), "events-end", query] as const,
    queryFn: ({ signal }) => fetchCaseEvents(id, query, signal),
    staleTime: 5_000,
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
