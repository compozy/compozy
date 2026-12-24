import { infiniteQueryOptions, keepPreviousData, queryOptions } from "@tanstack/react-query";

import {
  fetchCase,
  fetchCaseEvents,
  fetchCases,
  type CaseFilters,
  type CaseScope,
} from "../adapters/cases-api";
import {
  fetchQuietCheckIns,
  fetchQuietRows,
  type QuietReadQuery,
  type QuietRowsQuery,
} from "../adapters/quiet-api";
import { fetchStepPages, type WantedPages } from "./case-pages";
import { periodStart, stageOf, type CaseListSearch } from "./case-search";

const PAGE = 100;

/** One read of the list, whatever its page. */
type CasesRead = Omit<CaseFilters, "cursor"> & CaseScope;

export const caseKeys = {
  all: ["cases"] as const,
  lists: () => [...caseKeys.all, "list"] as const,
  list: (query: CasesRead) => [...caseKeys.lists(), query] as const,
  count: (query: CasesRead) => [...caseKeys.all, "count", query] as const,
  newer: () => [...caseKeys.all, "newer"] as const,
  details: () => [...caseKeys.all, "detail"] as const,
  /** One case in every scope: a change of the case makes all of them old. */
  detail: (id: string) => [...caseKeys.details(), id] as const,
  detailIn: (id: string, scope: CaseScope) => [...caseKeys.detail(id), scope] as const,
  session: (sessionId: string, scope: CaseScope) =>
    [...caseKeys.all, "session", sessionId, scope] as const,
  quiet: () => [...caseKeys.all, "quiet"] as const,
  quietRead: (query: QuietReadQuery) => [...caseKeys.quiet(), "read", query] as const,
  quietRows: (instanceId: string, query: QuietRowsQuery) =>
    [...caseKeys.quiet(), "rows", instanceId, query] as const,
};

/** The read query of a list address. A chosen profile narrows the scope of every profile. `now` is the minute that a period counts back from. */
export function casesQuery(search: CaseListSearch, now: number, scope: CaseScope): CasesRead {
  return {
    ...(search.profile ? { profile: search.profile } : scope),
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
export function casesListOptions(query: CasesRead) {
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
export function casesCountOptions(query: Omit<CaseFilters, "cursor" | "limit"> & CaseScope) {
  const counted = { ...query, limit: 1 };
  return queryOptions({
    queryKey: caseKeys.count(counted),
    queryFn: ({ signal }) => fetchCases(counted, signal),
    staleTime: 30_000,
    retry: false,
  });
}

/** Cases of any stage that match a key, a title or a URL. The daemon matches; this is one short page. */
export function caseSearchOptions(q: string, scope: CaseScope, limit: number) {
  const query = { ...scope, q, stage: "all", limit } as const;
  return queryOptions({
    queryKey: [...caseKeys.all, "search", query] as const,
    queryFn: ({ signal }) => fetchCases(query, signal),
    staleTime: 15_000,
    retry: false,
  });
}

/** The cases one session worked on. Two rows tell one case from several; the total says how many. */
export function sessionCasesOptions(sessionId: string, scope: CaseScope) {
  const query = { ...scope, session_id: sessionId, stage: "all", limit: 2 } as const;
  return queryOptions({
    queryKey: caseKeys.session(sessionId, scope),
    queryFn: ({ signal }) => fetchCases(query, signal),
    staleTime: 30_000,
    retry: false,
  });
}

export function caseOptions(id: string, scope: CaseScope, attemptId?: string) {
  return queryOptions({
    queryKey: caseKeys.detailIn(id, scope),
    queryFn: ({ signal }) => fetchCase(id, scope, attemptId, signal),
    staleTime: 5_000,
    // An absent or denied case stays so: no read again until the reader asks.
    retryOnMount: false,
    retry: false,
  });
}

/** How many cases of a query changed after the rows on screen were read. The daemon counts. */
export function casesNewerOptions(query: CasesRead, after: string) {
  const since = query.since && query.since > after ? query.since : after;
  const newer = { ...query, since, limit: 1 };
  return queryOptions({
    queryKey: [...caseKeys.newer(), newer] as const,
    queryFn: ({ signal }) => fetchCases(newer, signal),
    retry: false,
  });
}

/** The total of a query now. A case that stopped matching shows only here. It is read again with `newer`. */
export function casesNowOptions(query: CasesRead) {
  const now = { ...query, limit: 1 };
  return queryOptions({
    queryKey: [...caseKeys.newer(), "total", now] as const,
    queryFn: ({ signal }) => fetchCases(now, signal),
    retry: false,
  });
}

/** An attempt that no loaded page holds, read through the detail that brings it along. */
export function caseSelectedOptions(id: string, scope: CaseScope, attemptId: string) {
  return queryOptions({
    queryKey: [...caseKeys.detailIn(id, scope), "selected", attemptId] as const,
    queryFn: ({ signal }) => fetchCase(id, scope, attemptId, signal),
    staleTime: 5_000,
    retry: false,
  });
}

/** The pages that the reader asked for. A change reads them again from the first cursor. */
export function caseAttemptsOptions(
  id: string,
  scope: CaseScope,
  wanted: WantedPages,
  attemptId?: string
) {
  return queryOptions({
    queryKey: [...caseKeys.detailIn(id, scope), "attempts", wanted] as const,
    queryFn: ({ signal }) => fetchStepPages(id, scope, wanted, attemptId, signal),
    enabled: Object.keys(wanted).length > 0,
    placeholderData: keepPreviousData,
    staleTime: 5_000,
    retry: false,
  });
}

export const EVENTS_PAGE = 50;

/** The events of a case from the oldest one, page by page. */
export function caseEventsOptions(id: string, scope: CaseScope, kinds: readonly string[]) {
  const query = { ...(kinds.length > 0 ? { kind: [...kinds] } : {}), limit: EVENTS_PAGE };
  return infiniteQueryOptions({
    queryKey: [...caseKeys.detailIn(id, scope), "events", query] as const,
    queryFn: ({ pageParam, signal }) =>
      fetchCaseEvents(id, scope, { ...query, ...(pageParam ? { cursor: pageParam } : {}) }, signal),
    initialPageParam: "",
    getNextPageParam: page => page.next_cursor || undefined,
    staleTime: 5_000,
    retry: false,
  });
}

/** The newest page, so the end of a long case is in sight before the middle is loaded. */
export function caseEventsEndOptions(id: string, scope: CaseScope, kinds: readonly string[]) {
  const query = {
    ...(kinds.length > 0 ? { kind: [...kinds] } : {}),
    from: "end" as const,
    limit: EVENTS_PAGE,
  };
  return queryOptions({
    queryKey: [...caseKeys.detailIn(id, scope), "events-end", query] as const,
    queryFn: ({ signal }) => fetchCaseEvents(id, scope, query, signal),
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
