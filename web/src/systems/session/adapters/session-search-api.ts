import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_api";
import { apiClientFor, apiRequestFailed, requireResponseData } from "@/lib/api-client";
import { isRemoteComputerId, type ComputerId } from "@/lib/computer-scope";

import type {
  SessionSearchPreviewRequest,
  SessionSearchPreviewResponse,
  SessionSearchRequest,
  SessionSearchResponse,
} from "../types";
import { throwSessionRequestError } from "./session-api-errors";

/** Searches titles and message text across the sessions of one computer. */
export async function searchSessions(
  query: SessionSearchRequest,
  signal?: AbortSignal,
  computerId?: ComputerId
): Promise<SessionSearchResponse> {
  // A computer with an older version refuses a search that has a parameter it does not know.
  const request = isRemoteComputerId(computerId)
    ? query
    : { ...query, include_capabilities: false };
  const { data, error, response } = await apiClientFor(computerId).GET("/api/sessions/search", {
    params: { query: request },
    signal,
  });
  const failure = m.session_api_failed_to_search_sessions({}, { locale: getLocale() });
  if (apiRequestFailed(response, error)) throwSessionRequestError(response, error, failure);
  return requireResponseData(data, response, failure);
}

/** Reads the messages around one match of a conversation, and the matches of all of it. */
export async function fetchSessionSearchPreview(
  query: SessionSearchPreviewRequest,
  signal?: AbortSignal,
  computerId?: ComputerId
): Promise<SessionSearchPreviewResponse> {
  const { data, error, response } = await apiClientFor(computerId).GET(
    "/api/sessions/search/preview",
    { params: { query }, signal }
  );
  const failure = m.session_api_failed_to_preview_the_session({}, { locale: getLocale() });
  if (apiRequestFailed(response, error)) throwSessionRequestError(response, error, failure);
  return requireResponseData(data, response, failure);
}
