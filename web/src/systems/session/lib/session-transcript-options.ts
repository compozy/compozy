import {
  nextTranscriptPageParam,
  reconcileRefetchedTranscriptHead,
  transcriptPageFromResponse,
  transcriptPageMatchesFence,
  type TranscriptPageParam,
  transcriptPageRequest,
} from "@compozy/client-core";
import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_status";
import { infiniteQueryOptions, queryOptions } from "@tanstack/react-query";

import { isRemoteComputerId, type ComputerId } from "@/lib/computer-scope";
import { fetchSessionTranscript } from "../adapters/session-api";
import {
  fetchSessionTranscriptOutline,
  searchSessionTranscript,
  SESSION_TRANSCRIPT_SEARCH_LIMIT,
} from "../adapters/session-navigation-api";
import { isSessionUnavailable } from "../adapters/session-api-errors";
import { normalizeTranscriptSearchQuery } from "./session-navigation";
import type { SessionTranscriptSearchMode } from "../types";
import { sessionKeys } from "./query-keys";
import { isSessionStreamLive } from "./session-stream-liveness";
import { pruneInactiveSessionTranscripts } from "./session-cache-bounds";
import {
  queryKeyHasScope,
  SESSION_HEAVY_CACHE_POLICY,
  SESSION_TRANSCRIPT_STALE_TIME_MS,
} from "./session-query-policy";
import { type SessionTranscriptData } from "./session-transcript-query";
import { shareTranscriptData } from "./session-transcript-sharing";

/**
 * The transcript as an infinite query: the head page is the latest window, older
 * pages continue by `before_sequence` in `pageParam` and never change. Once
 * loaded, the head is owned by the live stream: a refetch (a mutation's reread,
 * a focus refetch) reconciles with what the stream applied meanwhile instead of
 * replacing it, because the stream will not carry those entries again.
 */
export function sessionTranscriptOptions(
  workspace: string,
  id: string,
  computerId?: ComputerId,
  locale: Locale = getLocale()
) {
  const queryKey = sessionKeys.forComputer(computerId).transcript(workspace, id);
  // A caught-up stream owns this page set. Refocusing an idle live session must
  // not walk its retained history again; explicit invalidations still reread it.
  const shouldRefetch = (query: { state: { isInvalidated: boolean } }) =>
    query.state.isInvalidated || !isSessionStreamLive(id, computerId);
  return infiniteQueryOptions({
    queryKey,
    queryFn: async ({ client, pageParam, signal }) => {
      const request = transcriptPageRequest(pageParam);
      const response = isRemoteComputerId(computerId)
        ? await fetchSessionTranscript(workspace, id, request, signal, computerId)
        : await fetchSessionTranscript(workspace, id, request, signal);
      if (!transcriptPageMatchesFence(response, pageParam)) {
        throw new Error(
          m.session_status_session_transcript_changed_while_loading_older_messages({}, { locale })
        );
      }
      const page = transcriptPageFromResponse(response);
      if (pageParam === undefined) pruneInactiveSessionTranscripts(client, queryKey);
      return pageParam === undefined
        ? reconcileRefetchedTranscriptHead(
            client.getQueryData<SessionTranscriptData>(queryKey),
            page
          )
        : page;
    },
    initialPageParam: undefined as TranscriptPageParam,
    getNextPageParam: nextTranscriptPageParam,
    // Live entries re-bound the pages; share unchanged entries by sequence, not position.
    structuralSharing: shareTranscriptData,
    staleTime: SESSION_TRANSCRIPT_STALE_TIME_MS,
    refetchOnMount: shouldRefetch,
    refetchOnWindowFocus: shouldRefetch,
    ...SESSION_HEAVY_CACHE_POLICY,
    enabled: !!id,
  });
}

// Navigation reads (S8/S9) sit under the detail key: mutation invalidation
// rereads them; the live-tail surface refresh (`exact` on detail) does not, so
// the hooks refresh on the host's coalesced key instead.
const SESSION_NAVIGATION_STALE_TIME_MS = 5_000;

/**
 * Full-history literal search. Each query string is its own cache entry, so a
 * stale response for an earlier query can never overwrite the current one;
 * Keep the previous list while the next query for this session loads.
 */
export function sessionTranscriptSearchOptions(
  workspace: string,
  id: string,
  query: string,
  limit = SESSION_TRANSCRIPT_SEARCH_LIMIT,
  computerId?: ComputerId,
  mode: SessionTranscriptSearchMode = "literal"
) {
  const q = normalizeTranscriptSearchQuery(query);
  const request = mode === "literal" ? { limit, q } : { limit, match: mode, q };
  const keys = sessionKeys.forComputer(computerId);
  const scope = keys.transcriptSearchRoot(workspace, id);
  return queryOptions({
    queryKey: keys.transcriptSearch(workspace, id, q, limit, mode),
    queryFn: ({ signal }) => searchSessionTranscript(workspace, id, request, signal, computerId),
    enabled: !!id && q.length > 0,
    placeholderData: (data, previous) =>
      previous && queryKeyHasScope(previous.queryKey, scope) ? data : undefined,
    staleTime: SESSION_NAVIGATION_STALE_TIME_MS,
    retry: false,
  });
}

/** The full retained outline includes one row per sent message across all senders. */
export function sessionTranscriptOutlineOptions(
  workspace: string,
  id: string,
  enabled = true,
  computerId?: ComputerId
) {
  return queryOptions({
    queryKey: sessionKeys.forComputer(computerId).transcriptOutline(workspace, id),
    queryFn: ({ signal }) => fetchSessionTranscriptOutline(workspace, id, signal, computerId),
    enabled: !!id && enabled,
    staleTime: SESSION_NAVIGATION_STALE_TIME_MS,
    retry: (count, error) => !isSessionUnavailable(error) && count < 1,
  });
}
