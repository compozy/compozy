import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_api";
import type { ComputerId } from "@/lib/computer-scope";
import { apiClientFor, apiRequestFailed, requireResponseData } from "@/lib/api-client";

import type {
  SessionTranscriptOutlineResponse,
  SessionTranscriptSearchQuery,
  SessionTranscriptSearchResponse,
} from "../types";
import { throwSessionRequestError } from "./session-api-errors";
import { sessionWorkspacePath } from "./session-workspace-path";

/*
 * Navigation reads over the target session's materialized transcript (task_08):
 * a bounded case-insensitive literal search across the full retained history
 * and the operator-message outline. Both are session-scoped inside the
 * workspace through the same route binder as every session read.
 */

/** The daemon's default page; the route caps at 1000 and reports `truncated` past the bound. */
export const SESSION_TRANSCRIPT_SEARCH_LIMIT = 200;
/** The route refuses longer queries; the bar stops before the request leaves. */
export const SESSION_TRANSCRIPT_SEARCH_MAX_BYTES = 4_096;

export async function searchSessionTranscript(
  workspaceId: string,
  id: string,
  query: SessionTranscriptSearchQuery,
  signal?: AbortSignal,
  computerId?: ComputerId
): Promise<SessionTranscriptSearchResponse> {
  const { data, error, response } =
    workspaceId === ""
      ? await apiClientFor(computerId).GET("/api/sessions/{session_id}/transcript/search", {
          params: { path: { session_id: id }, query: { ...query, all_profiles: true } },
          signal,
        })
      : await apiClientFor(computerId).GET(
          "/api/workspaces/{workspace_id}/sessions/{session_id}/transcript/search",
          {
            params: {
              path: { workspace_id: sessionWorkspacePath(workspaceId), session_id: id },
              query,
            },
            signal,
          }
        );
  if (apiRequestFailed(response, error)) {
    throwSessionRequestError(
      response,
      error,
      m.session_api_failed_to_search_session_id({ id }, { locale: getLocale() }),
      id
    );
  }
  return requireResponseData(
    data,
    response,
    m.session_api_failed_to_search_session_id({ id }, { locale: getLocale() })
  );
}

export async function fetchSessionTranscriptOutline(
  workspaceId: string,
  id: string,
  signal?: AbortSignal,
  computerId?: ComputerId
): Promise<SessionTranscriptOutlineResponse> {
  const { data, error, response } =
    workspaceId === ""
      ? await apiClientFor(computerId).GET("/api/sessions/{session_id}/transcript/outline", {
          params: { path: { session_id: id }, query: { all_profiles: true } },
          signal,
        })
      : await apiClientFor(computerId).GET(
          "/api/workspaces/{workspace_id}/sessions/{session_id}/transcript/outline",
          {
            params: { path: { workspace_id: sessionWorkspacePath(workspaceId), session_id: id } },
            signal,
          }
        );
  if (apiRequestFailed(response, error)) {
    throwSessionRequestError(
      response,
      error,
      m.session_api_failed_to_read_the_outline_of_session_id({ id }, { locale: getLocale() }),
      id
    );
  }
  return requireResponseData(
    data,
    response,
    m.session_api_failed_to_read_the_outline_of_session_id({ id }, { locale: getLocale() })
  );
}
