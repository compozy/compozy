import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_api";

import { apiClientFor, apiRequestFailed, requireResponseData } from "@/lib/api-client";
import type { ComputerId } from "@/lib/computer-scope";
import type { OperationQuery, OperationResponse } from "@/lib/api-contract";
// The session window imports the panel host, so use the session leaves here.
import { throwSessionRequestError } from "@/systems/session/adapters/session-api-errors";

export type SessionTracePage = OperationResponse<"getSessionTrace", 200>;
export type SessionTraceQuery = OperationQuery<"getSessionTrace">;

/** Reads turns and tool calls without their input and output. */
export async function fetchSessionTrace(
  workspaceId: string,
  sessionId: string,
  query: SessionTraceQuery,
  signal?: AbortSignal,
  computerId?: ComputerId
): Promise<SessionTracePage> {
  const { data, error, response } = await apiClientFor(computerId).GET(
    "/api/workspaces/{workspace_id}/sessions/{session_id}/trace",
    { params: { path: { workspace_id: workspaceId, session_id: sessionId }, query }, signal }
  );
  const failed = () =>
    m.session_api_failed_to_read_the_trace_of_session_id(
      { id: sessionId },
      { locale: getLocale() }
    );
  if (apiRequestFailed(response, error)) {
    throwSessionRequestError(response, error, failed(), sessionId);
  }
  return requireResponseData(data, response, failed());
}
