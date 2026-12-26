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

// Remote clients have one identity per computer. Only send filters a peer advertised.
const badgeSearchClients = new WeakSet<ReturnType<typeof apiClientFor>>();

/** Searches titles and message text across the sessions of one computer. */
export async function searchSessions(
  query: SessionSearchRequest,
  signal?: AbortSignal,
  computerId?: ComputerId
): Promise<SessionSearchResponse> {
  const client = apiClientFor(computerId);
  const remote = isRemoteComputerId(computerId);
  const request = remote ? { ...query } : { ...query, include_capabilities: false };
  if (remote && !badgeSearchClients.has(client)) delete request.badge;
  const run = (params: SessionSearchRequest) =>
    client.GET("/api/sessions/search", {
      params: { query: params },
      signal,
    });
  let result = await run(request);
  if (remote && result.response.ok) {
    if (result.response.headers.get("X-Compozy-Session-Search-Filters") === "badge") {
      badgeSearchClients.add(client);
      if (query.badge && !request.badge) result = await run(query);
    } else {
      badgeSearchClients.delete(client);
    }
  } else if (
    remote &&
    request.badge &&
    result.response.status === 400 &&
    result.error &&
    "field" in result.error &&
    result.error.field === "badge" &&
    result.error.code === "session_search_parameter_invalid"
  ) {
    // A linked computer can restart with an older daemon.
    badgeSearchClients.delete(client);
    delete request.badge;
    result = await run(request);
  }
  const { data, error, response } = result;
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
