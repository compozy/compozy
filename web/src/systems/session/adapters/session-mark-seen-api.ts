import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_api";
import {
  apiClientFor,
  apiErrorCode,
  apiRequestFailed,
  requireResponseData,
  type ComputerId,
} from "@/lib/api-client";

import type { OperationRequestBody, OperationResponse } from "@/lib/api-contract";
import * as list from "@compozy/i18n/messages/session_list";
import * as actions from "@compozy/i18n/messages/session_actions";
import type { SessionPayload } from "../types";
import { SessionApiError, throwSessionRequestError } from "./session-api-errors";
import { sessionWorkspacePath } from "./session-workspace-path";

/**
 * Clear the current signal. Leave every request open for an answer.
 */
export async function markSessionSeen(
  workspaceId: string,
  id: string,
  profile: string,
  signal?: AbortSignal,
  computerId?: ComputerId
): Promise<SessionPayload> {
  const { data, error, response } = await apiClientFor(computerId).POST(
    "/api/workspaces/{workspace_id}/sessions/{session_id}/mark-seen",
    {
      body: { acknowledge_blockers: true },
      params: {
        path: { workspace_id: sessionWorkspacePath(workspaceId), session_id: id },
        query: { profile },
      },
      signal,
    }
  );
  if (apiRequestFailed(response, error)) {
    throwSessionRequestError(
      response,
      error,
      m.session_api_failed_to_mark_session_id_as_seen({ id }, { locale: getLocale() }),
      id
    );
  }
  return requireResponseData(
    data,
    response,
    m.session_api_failed_to_mark_session_id_as_seen({ id }, { locale: getLocale() })
  ).session;
}

export type MarkSeenScope = OperationRequestBody<"markSessionsSeen">;

export async function markSessionsSeen(
  scope: MarkSeenScope,
  profile?: string,
  computerId?: ComputerId
): Promise<OperationResponse<"markSessionsSeen", 200>> {
  const fallback = actions.session_actions_couldnt_mark_the_session_as_seen(
    {},
    { locale: getLocale() }
  );
  const { data, error, response } = await apiClientFor(computerId).POST("/api/sessions/mark-seen", {
    params: { query: { profile } },
    body: { ...scope, acknowledge_blockers: true },
  });
  if (apiRequestFailed(response, error)) {
    const code = apiErrorCode(error);
    // A computer on an older release has no batch route.
    if (response.status === 404 && (!code || code === "route_not_found"))
      throw new SessionApiError(
        list.session_list_seen_needs_update({}, { locale: getLocale() }),
        response.status
      );
    throwSessionRequestError(response, error, fallback);
  }
  return requireResponseData(data, response, fallback);
}
