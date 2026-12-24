import { getLocale } from "@compozy/i18n";
import { queryOptions } from "@tanstack/react-query";

import { isRemoteComputerId, LOCAL_COMPUTER_ID, type ComputerId } from "@/lib/computer-scope";

import { SessionApiError } from "../adapters/session-api-errors";
import { fetchSessionCatalogPage } from "../adapters/session-catalog-api";
import { searchSessions } from "../adapters/session-search-api";
import type {
  SessionListFilters,
  SessionPayload,
  SessionSearchIndexSummary,
  SessionSearchMessageResult,
  SessionSearchRequest,
  SessionSearchResponse,
  SessionSearchSegment,
  SessionSearchSessionResult,
  SessionSearchTargetResult,
} from "../types";
import { sessionKeys } from "./query-keys";
import { REMOTE_SESSION_REFETCH_MS } from "./session-catalog-options";
import { getSessionDisplayTitle } from "./session-display-title";
import { caseFoldForSearch } from "./session-find-text";
import { normalizeSessionListFilters } from "./session-list-query";
import { withSessionComputer } from "./session-row-ref";
import { markNeedles, searchWords } from "./session-search-text";

/** Rows of one group from one computer. The daemon says when it has more. */
export const SESSION_SEARCH_LIMIT = 50;
/** An index that still grows gives more results to the same text. */
const SESSION_SEARCH_BUILDING_REFETCH_MS = 3_000;
const SESSION_SEARCH_STALE_TIME_MS = 5_000;

export type OwnedSessionSearchSession = Omit<SessionSearchSessionResult, "session"> & {
  session: SessionPayload;
};
export type OwnedSessionSearchMessage = Omit<SessionSearchMessageResult, "session"> & {
  session: SessionPayload;
};
export type OwnedSessionSearchTarget = Omit<SessionSearchTargetResult, "session"> & {
  session: SessionPayload;
};

/** The groups that have more rows than the answer, or that the search did not read to the end. */
export type SessionSearchTruncation = Readonly<SessionSearchResponse["truncated"]>;

/** What one computer answered. */
export interface SessionSearchAnswer {
  /** `null`: this computer is too old to search messages, so it answered with titles only. */
  readonly index: SessionSearchIndexSummary | null;
  readonly query: SessionSearchResponse["query"];
  readonly sessions: readonly OwnedSessionSearchSession[];
  readonly messages: readonly OwnedSessionSearchMessage[];
  /** Sessions that used a file or a command that the text names with `file:` or `cmd:`. */
  readonly targets: readonly OwnedSessionSearchTarget[];
  readonly truncated: SessionSearchTruncation;
}

/**
 * The request of one search. The route takes the population filters of the session list and
 * refuses each parameter it does not know, so the list's paging and display fields stay out.
 */
export function sessionSearchRequest(
  text: string,
  filters: SessionListFilters
): SessionSearchRequest {
  const list = normalizeSessionListFilters(filters);
  const request: SessionSearchRequest = {
    q: text.trim(),
    limit: list.limit ?? SESSION_SEARCH_LIMIT,
    archive: list.archive ?? "include",
    later: list.later ?? "include",
    workspace_id: list.workspace_id,
    all_workspaces: list.all_workspaces,
    workspace_ids: list.workspace_ids,
    workspace_match: list.workspace_match,
    profile: list.profile,
    all_profiles: list.all_profiles,
    agent: list.agent,
    agents: list.agents,
    agents_match: list.agents_match,
    model: list.model,
    model_match: list.model_match,
    kind: list.kind,
    kind_match: list.kind_match,
    label: list.label,
    exclude_label: list.exclude_label,
    unlabeled: list.unlabeled,
    without_label_group: list.without_label_group,
    label_catalog_revision: list.label_catalog_revision,
  };
  return definedFields(request);
}

/** Two equal requests share one cache entry, so an absent filter leaves no trace in the key. */
function definedFields(request: SessionSearchRequest): SessionSearchRequest {
  return Object.fromEntries(
    Object.entries(request).filter(([, value]) => value !== undefined)
  ) as SessionSearchRequest;
}

function answerOf(response: SessionSearchResponse, computerId: ComputerId): SessionSearchAnswer {
  const { index, query, truncated } = response;
  return {
    index,
    query,
    sessions: response.sessions.map(row => ({
      ...row,
      session: withSessionComputer<SessionPayload>(row.session, computerId),
    })),
    messages: response.messages.map(row => ({
      ...row,
      session: withSessionComputer<SessionPayload>(row.session, computerId),
    })),
    targets: response.targets.map(row => ({
      ...row,
      session: withSessionComputer<SessionPayload>(row.session, computerId),
    })),
    truncated,
  };
}

/** The order the daemon gives to titles, so the rows of an older computer join in place. */
function titleScore(title: string, text: string, session: SessionPayload): number {
  const folded = caseFoldForSearch(title).folded;
  const wanted = caseFoldForSearch(text).folded;
  const tier = folded === wanted ? 3_000 : folded.startsWith(wanted) ? 2_000 : 1_000;
  const activity = Date.parse(session.updated_at);
  return tier + (Number.isNaN(activity) ? 0 : activity / 1e13);
}

export function titleSegments(title: string, words: readonly string[]): SessionSearchSegment[] {
  return markNeedles(title, words).map(segment =>
    segment.match ? { text: segment.text, hit: true } : { text: segment.text }
  );
}

/** What a computer without the search route can answer: its session list, by title. */
async function searchTitles(
  request: SessionSearchRequest,
  signal: AbortSignal,
  computerId: ComputerId
): Promise<SessionSearchAnswer> {
  const page = await fetchSessionCatalogPage(
    { ...request, search_fields: "title_agent", skip_total: true },
    signal,
    computerId
  );
  const words = searchWords(request.q);
  return {
    index: null,
    query: { terms: words.map(text => ({ text })), filters: [] },
    sessions: page.sessions.map(row => {
      const session = withSessionComputer<SessionPayload>(row, computerId);
      const title = getSessionDisplayTitle(session, undefined, getLocale());
      return {
        session,
        title_segments: titleSegments(title, words),
        match_count: 0,
        score: titleScore(title, request.q.trim(), session),
      };
    }),
    messages: [],
    targets: [],
    truncated: { sessions: page.page.has_more, messages: false, targets: false },
  };
}

function lacksSearchRoute(error: unknown): boolean {
  return error instanceof SessionApiError && (error.status === 404 || error.status === 405);
}

/** The route does not take the text. The same text gets the same refusal. */
export function isSearchRefusal(error: unknown): boolean {
  return error instanceof SessionApiError && error.status === 400;
}

/** One search on one computer. Each text is its own entry: a late answer cannot replace a new one. */
export function sessionSearchOptions(
  request: SessionSearchRequest,
  computerId: ComputerId = LOCAL_COMPUTER_ID
) {
  return queryOptions({
    queryKey: sessionKeys.forComputer(computerId).search(request),
    queryFn: async ({ signal }): Promise<SessionSearchAnswer> => {
      if (!isRemoteComputerId(computerId)) {
        return answerOf(await searchSessions(request, signal), computerId);
      }
      try {
        return answerOf(await searchSessions(request, signal, computerId), computerId);
      } catch (error) {
        if (!lacksSearchRoute(error)) throw error;
        return searchTitles(request, signal, computerId);
      }
    },
    enabled: request.q !== "",
    staleTime: SESSION_SEARCH_STALE_TIME_MS,
    // Message text does not stay in memory after the screen that shows it.
    gcTime: SESSION_SEARCH_STALE_TIME_MS,
    refetchInterval: query => {
      if (query.state.data?.index?.state === "building") return SESSION_SEARCH_BUILDING_REFETCH_MS;
      if (isSearchRefusal(query.state.error)) return false;
      // Two changes come without an event that reaches the answer: a session on any computer that
      // starts to match, and a rewind on a linked computer that removes a message.
      return REMOTE_SESSION_REFETCH_MS;
    },
    refetchOnWindowFocus: false,
    // The daemon is on this computer. A paused read would keep removed text without a new answer.
    networkMode: "always",
    retry: false,
  });
}
