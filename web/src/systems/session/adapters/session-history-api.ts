import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_api";
import type { ComputerId } from "@/lib/computer-scope";
import { apiClient, apiClientFor, apiRequestFailed, requireResponseData } from "@/lib/api-client";

import type {
  FetchSessionEventsParams,
  SessionEventPayload,
  SessionRecapPayload,
  SessionUsagePayload,
  SessionUsageTurnsResponse,
  TurnHistoryPayload,
} from "../types";
import { throwSessionRequestError } from "./session-api-errors";
import { sessionWorkspacePath } from "./session-workspace-path";

export async function fetchSessionRecap(
  workspaceId: string,
  id: string,
  limit?: number,
  signal?: AbortSignal
): Promise<SessionRecapPayload> {
  const { data, error, response } = await apiClient.GET(
    "/api/workspaces/{workspace_id}/sessions/{session_id}/recap",
    {
      params: {
        path: { workspace_id: sessionWorkspacePath(workspaceId), session_id: id },
        query: limit === undefined ? undefined : { limit },
      },
      signal,
    }
  );
  if (apiRequestFailed(response, error)) {
    throwSessionRequestError(
      response,
      error,
      m.session_api_failed_to_fetch_session_recap_id({ id }, { locale: getLocale() }),
      id
    );
  }
  return requireResponseData(
    data,
    response,
    m.session_api_failed_to_fetch_session_recap_id({ id }, { locale: getLocale() })
  ).recap;
}

export async function fetchSessionUsage(
  workspaceId: string,
  id: string,
  signal?: AbortSignal,
  computerId?: ComputerId
): Promise<SessionUsagePayload> {
  const { data, error, response } = await apiClientFor(computerId).GET(
    "/api/workspaces/{workspace_id}/sessions/{session_id}/usage",
    {
      params: { path: { workspace_id: sessionWorkspacePath(workspaceId), session_id: id } },
      signal,
    }
  );
  if (apiRequestFailed(response, error)) {
    throwSessionRequestError(
      response,
      error,
      m.session_api_failed_to_fetch_session_usage_id({ id }, { locale: getLocale() }),
      id
    );
  }
  return requireResponseData(
    data,
    response,
    m.session_api_failed_to_fetch_session_usage_id({ id }, { locale: getLocale() })
  ).usage;
}

export async function fetchSessionEvents(
  workspaceId: string,
  id: string,
  params?: FetchSessionEventsParams,
  signal?: AbortSignal
): Promise<SessionEventPayload[]> {
  const { data, error, response } = await apiClient.GET(
    "/api/workspaces/{workspace_id}/sessions/{session_id}/events",
    {
      params: {
        path: { workspace_id: sessionWorkspacePath(workspaceId), session_id: id },
        query: params,
      },
      signal,
    }
  );
  if (apiRequestFailed(response, error)) {
    throwSessionRequestError(
      response,
      error,
      m.session_api_failed_to_fetch_session_events_id({ id }, { locale: getLocale() }),
      id
    );
  }
  return requireResponseData(
    data,
    response,
    m.session_api_failed_to_fetch_session_events_id({ id }, { locale: getLocale() })
  ).events;
}

export async function fetchSessionHistory(
  workspaceId: string,
  id: string,
  signal?: AbortSignal
): Promise<TurnHistoryPayload[]> {
  const { data, error, response } = await apiClient.GET(
    "/api/workspaces/{workspace_id}/sessions/{session_id}/history",
    {
      params: { path: { workspace_id: sessionWorkspacePath(workspaceId), session_id: id } },
      signal,
    }
  );
  if (apiRequestFailed(response, error)) {
    throwSessionRequestError(
      response,
      error,
      m.session_api_failed_to_fetch_session_history_id({ id }, { locale: getLocale() }),
      id
    );
  }
  return requireResponseData(
    data,
    response,
    m.session_api_failed_to_fetch_session_history_id({ id }, { locale: getLocale() })
  ).history;
}

export async function fetchSessionUsageTurns(
  workspaceId: string,
  id: string,
  signal?: AbortSignal,
  computerId?: ComputerId
): Promise<SessionUsageTurnsResponse> {
  const { data, error, response } = await apiClientFor(computerId).GET(
    "/api/workspaces/{workspace_id}/sessions/{session_id}/usage/turns",
    {
      params: { path: { workspace_id: sessionWorkspacePath(workspaceId), session_id: id } },
      signal,
    }
  );
  if (apiRequestFailed(response, error))
    throwSessionRequestError(
      response,
      error,
      m.session_api_failed_to_fetch_session_usage_turns_id({ id }, { locale: getLocale() }),
      id
    );
  return requireResponseData(
    data,
    response,
    m.session_api_failed_to_fetch_session_usage_turns_id({ id }, { locale: getLocale() })
  );
}
