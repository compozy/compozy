import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_api";
import {
  apiClientFor,
  apiRequestFailed,
  requireResponseData,
  type ComputerId,
} from "@/lib/api-client";

import type { SessionPayload } from "../types";
import { throwSessionRequestError } from "./session-api-errors";
import { sessionWorkspacePath } from "./session-workspace-path";

/**
 * Marks a session's Needs you as seen until it happens again. The daemon
 * refuses a session that still waits on an answer, a sign-in, or a stop.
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
