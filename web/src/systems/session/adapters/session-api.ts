import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_api";
import {
  apiClient,
  apiClientFor,
  apiErrorCode,
  apiErrorMessage,
  apiRequestFailed,
  computerApiPath,
  daemonFetch,
  requireResponseData,
  type ComputerId,
} from "@/lib/api-client";

import type {
  ApproveSessionParams,
  CreateSessionParams,
  SessionApprovalResponse,
  SessionPayload,
  SessionPromptRequest,
  SessionPromptResponse,
  SessionPromptSendResult,
  SessionRepairPayload,
  SessionRepairQuery,
  SetSessionRuntimeRequest,
  SessionPromptCancelResult,
} from "../types";
import {
  SessionApiError,
  SessionGoalCommandError,
  isSessionNotFound,
  SessionNotFoundError,
  throwSessionRequestError,
} from "./session-api-errors";

export {
  clearSessionParent,
  deleteSession,
  renameSession,
  setSessionParent,
  stopSession,
  type StopSessionOptions,
} from "./session-lifecycle-api";

export { fetchSessions } from "./session-catalog-api";
export {
  archiveSession,
  archiveSessionTree,
  deleteSessionTree,
  unarchiveSession,
} from "./session-archive-api";
export { compactSession } from "./session-compaction-api";
export { fetchSessionCommands, invokeSessionCommand } from "./session-command-api";
export { fetchSessionGoal, mutateSessionGoal } from "./session-goal-api";
export {
  cancelQueuedSessionPrompt,
  clearSessionInputs,
  fetchSessionInputs,
  promoteSessionInputToSteer,
  replaceSessionInput,
} from "./session-input-api";
export {
  buildSessionStreamUrl,
  fetchSessionInheritedTranscript,
  fetchSessionTranscript,
} from "./session-transcript-api";
export {
  AUTHORITATIVE_REWIND_REFUSAL_CODES,
  isAuthoritativeRewindRefusal,
  listSessionCheckpoints,
  previewSessionRewind,
  recoverCheckoutRewind,
  rewindSession,
} from "./session-rewind-api";
export type {
  ListSessionCheckpointsParams,
  RecoverCheckoutRewindRequest,
  RecoverCheckoutRewindResponse,
  SessionCheckpointFileState,
  SessionCheckpointPayload,
  SessionCheckpointsResponse,
  SessionRewindConflictingSession,
  SessionRewindFileAction,
  SessionRewindPreviewRequest,
  SessionRewindPreviewResponse,
  SessionRewindRequest,
  SessionRewindRestoredFile,
  SessionRewindResult,
} from "./session-rewind-api";
export {
  SessionApiError,
  SessionGoalCommandError,
  SessionNotFoundError,
} from "./session-api-errors";
export {
  answerSessionClarification,
  ClarificationNotAnswerableError,
  fetchSessionClarifications,
} from "./session-clarification-api";
export {
  fetchSessionInteractions,
  fetchSessionPendingWithDescendants,
  type FetchSessionInteractionsOptions,
} from "./session-interactions-api";
export {
  fetchSessionEvents,
  fetchSessionHistory,
  fetchSessionRecap,
  fetchSessionUsage,
  fetchSessionUsageTurns,
} from "./session-history-api";

export type {
  ApproveSessionParams,
  CreateSessionParams,
  FetchSessionEventsParams,
  PermissionDecision,
  SessionRepairQuery,
} from "../types";
import { sessionWorkspacePath } from "./session-workspace-path";

/** Session creation result; carries `computer_id` when the daemon resolved `computer: "auto"`. */
export type CreatedSessionPayload = SessionPayload & {
  computer_id?: ComputerId;
};

export async function createSession(
  params: CreateSessionParams,
  /** The profile that will own the session. Omitting it files into `default`. */
  profile?: string,
  signal?: AbortSignal,
  computerId?: ComputerId
): Promise<CreatedSessionPayload> {
  const { data, error, response } = await apiClientFor(computerId).POST("/api/sessions", {
    body: params,
    params: { query: profile ? { profile } : {} },
    signal,
  });
  if (apiRequestFailed(response, error)) {
    if (response.status === 409) {
      if (apiErrorCode(error) || apiErrorMessage(error)) {
        throwSessionRequestError(
          response,
          error,
          m.session_api_max_sessions_reached({}, { locale: getLocale() })
        );
      }
      throw new SessionApiError(
        m.session_api_max_sessions_reached({}, { locale: getLocale() }),
        409
      );
    }
    throwSessionRequestError(
      response,
      error,
      m.session_api_failed_to_create_session({}, { locale: getLocale() })
    );
  }
  const payload = requireResponseData(
    data,
    response,
    m.session_api_failed_to_create_session({}, { locale: getLocale() })
  );
  if (payload.computer_id) {
    return { ...payload.session, computer_id: payload.computer_id };
  }
  return payload.session;
}

export async function fetchSession(
  workspaceId: string,
  id: string,
  signal?: AbortSignal,
  computerId?: ComputerId
): Promise<SessionPayload> {
  const { data, error, response } = await apiClientFor(computerId).GET(
    "/api/workspaces/{workspace_id}/sessions/{session_id}",
    {
      params: {
        path: { workspace_id: sessionWorkspacePath(workspaceId), session_id: id },
        query: { include_health: true, all_profiles: true },
      },
      signal,
    }
  );
  if (apiRequestFailed(response, error)) {
    throwSessionRequestError(
      response,
      error,
      m.session_api_failed_to_fetch_session_id({ id }, { locale: getLocale() }),
      id
    );
  }
  return requireResponseData(
    data,
    response,
    m.session_api_failed_to_fetch_session_id({ id }, { locale: getLocale() })
  ).session;
}

async function checkMissingSession(response: Response, id: string): Promise<void> {
  if (response.status !== 404) return;
  const error: unknown = await response.json().catch(() => null);
  if (isSessionNotFound(response.status, apiErrorCode(error))) throw new SessionNotFoundError(id);
}

export async function cancelSessionPrompt(
  workspaceId: string,
  id: string,
  signal?: AbortSignal,
  computerId?: ComputerId
): Promise<SessionPromptCancelResult | null> {
  const request = new Request(
    new URL(
      computerApiPath(
        computerId,
        `/api/workspaces/${encodeURIComponent(sessionWorkspacePath(workspaceId))}/sessions/${encodeURIComponent(id)}/prompt/cancel`
      ),
      typeof window === "undefined" ? "http://localhost" : window.location.origin
    ),
    {
      method: "POST",
      signal,
    }
  );
  const response = await daemonFetch(request);
  if (!response.ok) {
    await checkMissingSession(response, id);
    throw new SessionApiError(
      m.session_api_failed_to_cancel_prompt_for_session_id_status(
        { id, status: response.status },
        { locale: getLocale() }
      ),
      response.status,
      id
    );
  }
  // The verdict rides the 200 body; a daemon that sent none leaves it unknown.
  try {
    const body = (await response.json()) as SessionPromptCancelResult;
    return typeof body?.outcome === "string" ? body : null;
  } catch {
    return null;
  }
}

function isPromptEventStream(response: Response): boolean {
  return (response.headers.get("content-type") ?? "").toLowerCase().includes("text/event-stream");
}

/**
 * Busy-send entry point: the daemon answers a busy session with the JSON
 * disposition envelope. When the session turned idle before admission it
 * starts a direct turn and streams it instead; the stream is released
 * immediately (the turn runs detached and the live tail renders it) and the
 * caller learns the send became a direct turn.
 */
export async function sendSessionPrompt(
  workspaceId: string,
  id: string,
  params: SessionPromptRequest,
  signal?: AbortSignal,
  computerId?: ComputerId
): Promise<SessionPromptSendResult> {
  const { data, error, response } = await apiClientFor(computerId).POST(
    "/api/workspaces/{workspace_id}/sessions/{session_id}/prompt",
    {
      params: { path: { workspace_id: sessionWorkspacePath(workspaceId), session_id: id } },
      body: params,
      parseAs: "stream",
      signal,
    }
  );
  if (apiRequestFailed(response, error)) {
    if (error && "prompt" in error && error.prompt.goal) {
      throw new SessionGoalCommandError(error.prompt.goal, response.status, id);
    }
    throwSessionRequestError(
      response,
      error,
      m.session_api_failed_to_send_prompt_to_session_id({ id }, { locale: getLocale() }),
      id
    );
  }
  const body = requireResponseData(
    data,
    response,
    m.session_api_failed_to_send_prompt_to_session_id({ id }, { locale: getLocale() })
  );
  if (isPromptEventStream(response)) {
    await body?.cancel();
    return {
      direct_turn: true,
      idempotency_key: params.idempotency_key,
      message_id: params.message_id,
    };
  }
  // The daemon's JSON envelope; the generated response type owns its shape.
  const result: SessionPromptResponse = await new Response(body).json();
  if (!("prompt" in result)) {
    throw new SessionApiError(
      m.session_api_failed_to_send_prompt_to_session_id_invalid({ id }, { locale: getLocale() }),
      500,
      id
    );
  }
  return result.prompt.goal ?? result.prompt;
}

export async function setSessionRuntime(
  workspaceId: string,
  id: string,
  params: SetSessionRuntimeRequest,
  signal?: AbortSignal,
  computerId?: ComputerId,
  profile?: string
): Promise<SessionPayload> {
  const { data, error, response } = await apiClientFor(computerId).PUT(
    "/api/workspaces/{workspace_id}/sessions/{session_id}/runtime",
    {
      params: {
        path: { workspace_id: sessionWorkspacePath(workspaceId), session_id: id },
        query: { profile },
      },
      body: params,
      signal,
    }
  );
  if (apiRequestFailed(response, error)) {
    throwSessionRequestError(
      response,
      error,
      m.session_api_failed_to_save_runtime_for_session_id({ id }, { locale: getLocale() }),
      id
    );
  }
  return requireResponseData(
    data,
    response,
    m.session_api_failed_to_save_runtime_for_session_id({ id }, { locale: getLocale() })
  ).session;
}

export async function clearSessionRuntime(
  workspaceId: string,
  id: string,
  expectedRevision: number,
  signal?: AbortSignal
): Promise<SessionPayload> {
  const { data, error, response } = await apiClient.DELETE(
    "/api/workspaces/{workspace_id}/sessions/{session_id}/runtime",
    {
      params: {
        path: { workspace_id: sessionWorkspacePath(workspaceId), session_id: id },
        query: { expected_revision: expectedRevision },
      },
      signal,
    }
  );
  if (apiRequestFailed(response, error)) {
    throwSessionRequestError(
      response,
      error,
      m.session_api_failed_to_clear_runtime_for_session_id({ id }, { locale: getLocale() }),
      id
    );
  }
  return requireResponseData(
    data,
    response,
    m.session_api_failed_to_clear_runtime_for_session_id({ id }, { locale: getLocale() })
  ).session;
}

export async function repairSession(
  workspaceId: string,
  id: string,
  query: SessionRepairQuery = {},
  signal?: AbortSignal
): Promise<SessionRepairPayload> {
  const { data, error, response } = await apiClient.POST(
    "/api/workspaces/{workspace_id}/sessions/{session_id}/repair",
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
      m.session_api_failed_to_repair_session_id({ id }, { locale: getLocale() }),
      id
    );
  }
  return requireResponseData(
    data,
    response,
    m.session_api_failed_to_repair_session_id({ id }, { locale: getLocale() })
  ).repair;
}

function isPlainObject(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

function isSessionEnvelope(value: unknown): value is { session: SessionPayload } {
  return (
    isPlainObject(value) && isPlainObject(value.session) && typeof value.session.id === "string"
  );
}

export async function clearSessionConversation(
  workspaceId: string,
  id: string,
  signal?: AbortSignal
): Promise<SessionPayload> {
  const origin = typeof window === "undefined" ? "http://localhost" : window.location.origin;
  const path = `/api/workspaces/${encodeURIComponent(workspaceId)}/sessions/${encodeURIComponent(id)}/clear`;
  const response = await daemonFetch(
    new Request(new URL(path, origin), { method: "POST", signal })
  );
  if (!response.ok) {
    await checkMissingSession(response, id);
    const message =
      response.status === 409
        ? m.session_api_cannot_clear_session_id_while_a_prompt_is({ id }, { locale: getLocale() })
        : m.session_api_failed_to_clear_session_id_status(
            { id, status: response.status },
            { locale: getLocale() }
          );
    throw new SessionApiError(message, response.status, id);
  }
  const body: unknown = await response.json();
  if (!isSessionEnvelope(body)) {
    throw new SessionApiError(
      m.session_api_failed_to_clear_session_id_invalid_response_payload(
        { id },
        { locale: getLocale() }
      ),
      response.status,
      id
    );
  }
  return body.session;
}

/**
 * Sends one permission decision. The first decision wins and a later one still gets a 200, with
 * `outcome: "already-resolved"`, so read the outcome before you report a delivery.
 */
export async function approveSession(
  workspaceId: string,
  id: string,
  params: ApproveSessionParams,
  signal?: AbortSignal,
  computerId?: ComputerId
): Promise<SessionApprovalResponse | undefined> {
  const { data, error, response } = await apiClientFor(computerId).POST(
    "/api/workspaces/{workspace_id}/sessions/{session_id}/approve",
    {
      params: { path: { workspace_id: sessionWorkspacePath(workspaceId), session_id: id } },
      body: params,
      signal,
    }
  );
  if (apiRequestFailed(response, error)) {
    throwSessionRequestError(
      response,
      error,
      m.session_api_failed_to_approve_permission({}, { locale: getLocale() }),
      id
    );
  }
  return data;
}
