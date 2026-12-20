import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_api";
import type { ComputerId } from "@/lib/computer-scope";
import { apiClientFor, apiRequestFailed, requireResponseData } from "@/lib/api-client";

import type {
  SessionInteractionRecord,
  SessionInteractionStatus,
  SessionPendingInteraction,
} from "../types";
import { throwSessionRequestError } from "./session-api-errors";
import { sessionWorkspacePath } from "./session-workspace-path";

export interface FetchSessionInteractionsOptions {
  /** Daemon status filter; the daemon defaults to the actionable set (`pending` + `orphaned`). */
  status?: SessionInteractionStatus;
  signal?: AbortSignal;
  computerId?: ComputerId;
}

/**
 * Restart-durable interaction records for one session. The session payload only
 * embeds actionable rows, so a settled decision — expired by a daemon restart,
 * timed out, or resolved — is read here by explicit status. The daemon owns the
 * status vocabulary and rejects unknown values with 400.
 */
export async function fetchSessionInteractions(
  workspaceId: string,
  id: string,
  options: FetchSessionInteractionsOptions = {}
): Promise<SessionInteractionRecord[]> {
  const { data, error, response } = await apiClientFor(options.computerId).GET(
    "/api/workspaces/{workspace_id}/sessions/{session_id}/interactions",
    {
      params: {
        path: { workspace_id: sessionWorkspacePath(workspaceId), session_id: id },
        query: options.status === undefined ? {} : { status: options.status },
      },
      signal: options.signal,
    }
  );
  if (apiRequestFailed(response, error)) {
    throwSessionRequestError(
      response,
      error,
      m.session_api_failed_to_fetch_interactions_for_session_id({ id }, { locale: getLocale() }),
      id
    );
  }
  return requireResponseData(
    data,
    response,
    m.session_api_failed_to_fetch_interactions_for_session_id({ id }, { locale: getLocale() })
  ).interactions;
}

/** A session's waiting asks and, for a main session, those of every session it started. */
export async function fetchSessionPendingWithDescendants(
  workspaceId: string,
  id: string,
  signal?: AbortSignal,
  computerId?: ComputerId
): Promise<SessionPendingInteraction[]> {
  const { data, error, response } = await apiClientFor(computerId).GET(
    "/api/workspaces/{workspace_id}/sessions/{session_id}/pending-interactions",
    {
      params: {
        path: { workspace_id: sessionWorkspacePath(workspaceId), session_id: id },
        query: { descendants: true },
      },
      signal,
    }
  );
  if (apiRequestFailed(response, error)) {
    throwSessionRequestError(
      response,
      error,
      m.session_api_failed_to_fetch_requests_for_session_id({ id }, { locale: getLocale() }),
      id
    );
  }
  return requireResponseData(
    data,
    response,
    m.session_api_failed_to_fetch_requests_for_session_id({ id }, { locale: getLocale() })
  ).interactions;
}
