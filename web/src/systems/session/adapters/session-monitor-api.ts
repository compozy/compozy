import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_api";
import type { ComputerId } from "@/lib/computer-scope";
import { apiClientFor, apiRequestFailed, requireResponseData } from "@/lib/api-client";
import type { OperationResponse } from "@/lib/api-contract";

import { throwSessionRequestError } from "./session-api-errors";
import { sessionWorkspacePath } from "./session-workspace-path";

export type SessionMonitorsResponse = OperationResponse<"listSessionMonitors", 200>;
export type SessionMonitorPayload = SessionMonitorsResponse["monitors"][number];
export type SessionMonitorCancelResponse = OperationResponse<"cancelSessionMonitor", 200>;

/** Reads the session's monitors across authorized profiles, active first, newest first. */
export async function fetchSessionMonitors(
  workspaceId: string,
  sessionId: string,
  signal?: AbortSignal,
  computerId?: ComputerId
): Promise<SessionMonitorsResponse> {
  const { data, error, response } = await apiClientFor(computerId).GET(
    "/api/workspaces/{workspace_id}/sessions/{session_id}/monitors",
    {
      params: {
        path: { workspace_id: sessionWorkspacePath(workspaceId), session_id: sessionId },
        query: { all_profiles: true },
      },
      signal,
    }
  );
  if (apiRequestFailed(response, error)) {
    throwSessionRequestError(
      response,
      error,
      m.session_api_failed_to_fetch_monitors({}, { locale: getLocale() }),
      sessionId
    );
  }
  return requireResponseData(
    data,
    response,
    m.session_api_failed_to_fetch_monitors({}, { locale: getLocale() })
  );
}

/** Cancels one monitor in its session's owner profile; the session is not woken. */
export async function cancelSessionMonitor(
  workspaceId: string,
  sessionId: string,
  profile: string,
  monitorId: string,
  computerId?: ComputerId
): Promise<SessionMonitorCancelResponse> {
  const { data, error, response } = await apiClientFor(computerId).POST(
    "/api/workspaces/{workspace_id}/sessions/{session_id}/monitors/{monitor_id}/cancel",
    {
      params: {
        path: {
          workspace_id: sessionWorkspacePath(workspaceId),
          session_id: sessionId,
          monitor_id: monitorId,
        },
        query: { profile },
      },
    }
  );
  if (apiRequestFailed(response, error)) {
    // A 404 here is a settled or unknown monitor, not a missing session.
    throwSessionRequestError(
      response,
      error,
      m.session_api_failed_to_cancel_monitor_monitor_id(
        { monitor_id: monitorId },
        { locale: getLocale() }
      )
    );
  }
  return requireResponseData(
    data,
    response,
    m.session_api_failed_to_cancel_monitor_monitor_id(
      { monitor_id: monitorId },
      { locale: getLocale() }
    )
  );
}
