import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_api";
import type { ComputerId } from "@/lib/computer-scope";
import { apiClientFor, apiRequestFailed, requireResponseData } from "@/lib/api-client";

import type { SessionPullRequestRefreshResult } from "../lib/session-pull-request";
import { throwSessionRequestError } from "./session-api-errors";

/**
 * Refreshes the session's PR facts synchronously (10 s, daemon-side). A forge
 * failure with cached facts still answers 200 with `lookup.state = "error"`; a
 * failure without them is a 502 `forge_unavailable` carrying the cause.
 */
export async function refreshSessionPullRequest(
  sessionId: string,
  profile: string | undefined,
  signal?: AbortSignal,
  computerId?: ComputerId
): Promise<SessionPullRequestRefreshResult> {
  const fallback = m.session_api_failed_to_refresh_the_pull_request_of_session(
    {
      session_id: sessionId,
    },
    { locale: getLocale() }
  );
  const { data, error, response } = await apiClientFor(computerId).POST(
    "/api/sessions/{session_id}/pull-request/refresh",
    {
      params: { path: { session_id: sessionId }, ...(profile ? { query: { profile } } : {}) },
      signal,
    }
  );
  if (apiRequestFailed(response, error)) {
    throwSessionRequestError(response, error, fallback, sessionId);
  }
  return requireResponseData(data, response, fallback);
}
