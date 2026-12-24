import { queryOptions } from "@tanstack/react-query";

import { isRemoteComputerId, LOCAL_COMPUTER_ID, type ComputerId } from "@/lib/computer-scope";

import { SessionApiError } from "../adapters/session-api-errors";
import { fetchSessionSearchPreview } from "../adapters/session-search-api";
import type { SessionSearchPreviewRequest } from "../types";
import { sessionKeys } from "./query-keys";

const SESSION_SEARCH_PREVIEW_STALE_TIME_MS = 5_000;

/** The message of a match was removed after the search found it. */
export function isSessionSearchMatchGone(error: unknown): boolean {
  return error instanceof SessionApiError && error.code === "session_search_match_gone";
}

/**
 * A part of one conversation, read from the computer that owns it. Each session, text and message
 * is its own entry, so a late answer cannot replace the preview of another result.
 */
export function sessionSearchPreviewOptions(
  request: SessionSearchPreviewRequest,
  computerId: ComputerId = LOCAL_COMPUTER_ID
) {
  return queryOptions({
    queryKey: sessionKeys.forComputer(computerId).searchPreview(request),
    queryFn: ({ signal }) =>
      isRemoteComputerId(computerId)
        ? fetchSessionSearchPreview(request, signal, computerId)
        : fetchSessionSearchPreview(request, signal),
    enabled: request.session_id !== "",
    staleTime: SESSION_SEARCH_PREVIEW_STALE_TIME_MS,
    refetchOnWindowFocus: false,
    retry: false,
  });
}
