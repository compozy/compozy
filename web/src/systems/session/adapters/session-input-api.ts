import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_api";
import type { ComputerId } from "@/lib/computer-scope";
import { apiClientFor, apiRequestFailed, requireResponseData } from "@/lib/api-client";

import type {
  PromoteSessionInputRequest,
  ReplaceSessionInputRequest,
  SessionInputClearResponse,
  SessionInputPayload,
  SessionInputsResponse,
  SessionPromptPayload,
} from "../types";
import { throwSessionRequestError } from "./session-api-errors";
import { sessionWorkspacePath } from "./session-workspace-path";

// A missing entry has the same HTTP status as a missing session. The queue
// list owns session availability, so keep the entry mutation's 404 generic.
function throwQueueEntryError(
  response: Response,
  error: unknown,
  fallback: string,
  sessionId: string
): never {
  throwSessionRequestError(
    response,
    error,
    fallback,
    response.status === 404 ? undefined : sessionId
  );
}

export async function cancelQueuedSessionPrompt(
  workspaceId: string,
  id: string,
  queueEntryId: string,
  signal?: AbortSignal,
  computerId?: ComputerId
): Promise<SessionPromptPayload> {
  const { data, error, response } = await apiClientFor(computerId).DELETE(
    "/api/workspaces/{workspace_id}/sessions/{session_id}/prompt/queue/{queue_entry_id}",
    {
      params: {
        path: {
          workspace_id: sessionWorkspacePath(workspaceId),
          session_id: id,
          queue_entry_id: queueEntryId,
        },
      },
      signal,
    }
  );
  if (apiRequestFailed(response, error)) {
    throwQueueEntryError(
      response,
      error,
      m.session_api_failed_to_cancel_queued_prompt_queue_entry_id(
        {
          queue_entry_id: queueEntryId,
          id,
        },
        { locale: getLocale() }
      ),
      id
    );
  }
  return requireResponseData(
    data,
    response,
    m.session_api_failed_to_cancel_queued_prompt_queue_entry_id(
      {
        queue_entry_id: queueEntryId,
        id,
      },
      { locale: getLocale() }
    )
  ).prompt;
}

/**
 * Explicit clear-all (ADR-003): every removed entry is traced by the daemon.
 * The answer carries each entry's resulting status — `canceled` for removed
 * rows, `dispatching` for one already in flight, which is never canceled
 * implicitly — so the cache can keep exactly what survived.
 */
export async function clearSessionInputs(
  workspaceId: string,
  id: string,
  expectedQueuedIds: string[],
  signal?: AbortSignal,
  computerId?: ComputerId
): Promise<SessionInputClearResponse> {
  const { data, error, response } = await apiClientFor(computerId).DELETE(
    "/api/workspaces/{workspace_id}/sessions/{session_id}/prompt/queue",
    {
      params: {
        path: { workspace_id: sessionWorkspacePath(workspaceId), session_id: id },
        query: { expected_queued_ids: JSON.stringify(expectedQueuedIds) },
      },
      signal,
    }
  );
  if (apiRequestFailed(response, error)) {
    throwSessionRequestError(
      response,
      error,
      m.session_api_failed_to_clear_the_queue_for_session_id({ id }, { locale: getLocale() }),
      id
    );
  }
  return requireResponseData(
    data,
    response,
    m.session_api_failed_to_clear_the_queue_for_session_id({ id }, { locale: getLocale() })
  );
}

export async function fetchSessionInputs(
  workspaceId: string,
  id: string,
  signal?: AbortSignal,
  computerId?: ComputerId
): Promise<SessionInputsResponse> {
  const { data, error, response } = await apiClientFor(computerId).GET(
    "/api/workspaces/{workspace_id}/sessions/{session_id}/prompt/queue",
    {
      params: { path: { workspace_id: sessionWorkspacePath(workspaceId), session_id: id } },
      signal,
    }
  );
  if (apiRequestFailed(response, error)) {
    throwSessionRequestError(
      response,
      error,
      m.session_api_failed_to_fetch_pending_inputs_for_session_id({ id }, { locale: getLocale() }),
      id
    );
  }
  return requireResponseData(
    data,
    response,
    m.session_api_failed_to_fetch_pending_inputs_for_session_id({ id }, { locale: getLocale() })
  );
}

export async function replaceSessionInput(
  workspaceId: string,
  id: string,
  queueEntryId: string,
  params: ReplaceSessionInputRequest,
  signal?: AbortSignal,
  computerId?: ComputerId
): Promise<SessionInputPayload> {
  const { data, error, response } = await apiClientFor(computerId).PUT(
    "/api/workspaces/{workspace_id}/sessions/{session_id}/prompt/queue/{queue_entry_id}",
    {
      params: {
        path: {
          workspace_id: sessionWorkspacePath(workspaceId),
          session_id: id,
          queue_entry_id: queueEntryId,
        },
      },
      body: params,
      signal,
    }
  );
  if (apiRequestFailed(response, error)) {
    throwQueueEntryError(
      response,
      error,
      m.session_api_failed_to_replace_pending_input_queue_entry_id(
        {
          queue_entry_id: queueEntryId,
          id,
        },
        { locale: getLocale() }
      ),
      id
    );
  }
  return requireResponseData(
    data,
    response,
    m.session_api_failed_to_replace_pending_input_queue_entry_id(
      {
        queue_entry_id: queueEntryId,
        id,
      },
      { locale: getLocale() }
    )
  ).input;
}

export async function promoteSessionInputToSteer(
  workspaceId: string,
  id: string,
  queueEntryId: string,
  params: PromoteSessionInputRequest,
  signal?: AbortSignal,
  computerId?: ComputerId
): Promise<SessionPromptPayload> {
  const { data, error, response } = await apiClientFor(computerId).POST(
    "/api/workspaces/{workspace_id}/sessions/{session_id}/prompt/queue/{queue_entry_id}/steer",
    {
      params: {
        path: {
          workspace_id: sessionWorkspacePath(workspaceId),
          session_id: id,
          queue_entry_id: queueEntryId,
        },
      },
      body: params,
      signal,
    }
  );
  if (apiRequestFailed(response, error)) {
    throwQueueEntryError(
      response,
      error,
      m.session_api_failed_to_steer_pending_input_queue_entry_id(
        {
          queue_entry_id: queueEntryId,
          id,
        },
        { locale: getLocale() }
      ),
      id
    );
  }
  return requireResponseData(
    data,
    response,
    m.session_api_failed_to_steer_pending_input_queue_entry_id(
      { queue_entry_id: queueEntryId, id },
      { locale: getLocale() }
    )
  ).prompt;
}
