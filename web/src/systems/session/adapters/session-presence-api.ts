import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_api";
import { apiClientFor, apiRequestFailed, requireResponseData } from "@/lib/api-client";
import type { ComputerId } from "@/lib/computer-scope";

import type { SessionPresenceRequest } from "../types";
import { throwSessionRequestError } from "./session-api-errors";
import { sessionWorkspacePath } from "./session-workspace-path";

export type SessionPresenceRenewalResult = "renewed" | "lease-invalid" | "retryable-error";

/**
 * The operator presence lease: how the daemon knows a session is being watched.
 *
 * Acquiring returns an opaque lease id; renewing and releasing require it, so
 * one client can never release another's lease and a second open window keeps
 * the session seen. While any lease is live, a turn that settles is marked seen
 * in the same step and never becomes `done`.
 *
 * Operator scope: a request carrying agent identity is denied by the daemon.
 */
async function postPresence(
  workspaceId: string,
  sessionId: string,
  body: SessionPresenceRequest,
  signal?: AbortSignal,
  computerId?: ComputerId
) {
  return apiClientFor(computerId).POST(
    "/api/workspaces/{workspace_id}/sessions/{session_id}/presence",
    {
      params: { path: { workspace_id: sessionWorkspacePath(workspaceId), session_id: sessionId } },
      body,
      signal,
    }
  );
}

/** Acquire returns the lease id every later call must present. */
export async function acquireSessionPresence(
  workspaceId: string,
  sessionId: string,
  signal?: AbortSignal,
  computerId?: ComputerId
): Promise<string> {
  const { data, error, response } = await postPresence(
    workspaceId,
    sessionId,
    { visible: true },
    signal,
    computerId
  );
  if (apiRequestFailed(response, error)) {
    throwSessionRequestError(
      response,
      error,
      m.session_api_failed_to_report_session_presence({}, { locale: getLocale() })
    );
  }
  return requireResponseData(
    data,
    response,
    m.session_api_failed_to_report_session_presence({}, { locale: getLocale() })
  ).lease_id;
}

/** Renew keeps the lease alive well inside its TTL and classifies failures for the lease loop. */
export async function renewSessionPresence(
  workspaceId: string,
  sessionId: string,
  leaseId: string,
  signal?: AbortSignal,
  computerId?: ComputerId
): Promise<SessionPresenceRenewalResult> {
  try {
    const { error, response } = await postPresence(
      workspaceId,
      sessionId,
      { visible: true, lease_id: leaseId },
      signal,
      computerId
    );
    if (!apiRequestFailed(response, error)) return "renewed";
    if (response.status === 404 || response.status === 409) return "lease-invalid";
    return "retryable-error";
  } catch {
    return "retryable-error";
  }
}

/** Release on blur so a backgrounded session can go `done` again. */
export async function releaseSessionPresence(
  workspaceId: string,
  sessionId: string,
  leaseId: string,
  computerId?: ComputerId
): Promise<void> {
  await postPresence(
    workspaceId,
    sessionId,
    { visible: false, lease_id: leaseId },
    undefined,
    computerId
  );
}
