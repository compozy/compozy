import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_api";
import type { ComputerId } from "@/lib/computer-scope";
import { apiClientFor, apiRequestFailed, requireResponseData } from "@/lib/api-client";

import type {
  AnswerClarificationBody,
  AnswerClarificationResult,
  ClarificationPending,
} from "../types";
import { SessionApiError, throwSessionRequestError } from "./session-api-errors";
import { sessionWorkspacePath } from "./session-workspace-path";

/**
 * A clarification answer was rejected because the request already left the live broker map
 * (answered elsewhere, timed out, canceled, or the session stopped). Distinct from a retryable
 * failure so the card can hide instead of offering a doomed retry.
 */
export class ClarificationNotAnswerableError extends SessionApiError {
  constructor(id: string, requestId: string) {
    super(
      m.session_api_clarification_request_id_is_no_longer_answerable(
        { request_id: requestId },
        { locale: getLocale() }
      ),
      409,
      id
    );
    this.name = "ClarificationNotAnswerableError";
  }
}

/**
 * The live pending clarification projection for one session — the exact authority for pending
 * truth (zero or one request). Transcript `clarify` events are only wake signals into this read.
 */
export async function fetchSessionClarifications(
  workspaceId: string,
  id: string,
  signal?: AbortSignal,
  computerId?: ComputerId
): Promise<ClarificationPending[]> {
  const { data, error, response } = await apiClientFor(computerId).GET(
    "/api/workspaces/{workspace_id}/sessions/{session_id}/clarifications",
    {
      params: { path: { workspace_id: sessionWorkspacePath(workspaceId), session_id: id } },
      signal,
    }
  );
  if (apiRequestFailed(response, error)) {
    throwSessionRequestError(
      response,
      error,
      m.session_api_failed_to_fetch_clarifications_for_session_id({ id }, { locale: getLocale() }),
      id
    );
  }
  return requireResponseData(
    data,
    response,
    m.session_api_failed_to_fetch_clarifications_for_session_id({ id }, { locale: getLocale() })
  ).clarifications;
}

/**
 * Resolve one live clarification. The body carries a zero-based `choice_index` for a single
 * choice, a non-empty list of zero-based `choice_indices` for a multiple question, or a non-empty
 * `text`; a multiple question that allows free text accepts `choice_indices` together with
 * `text`. `choice_index` stays mutually exclusive with `text`. A questionnaire carries an ordered
 * `answers` batch, or `cancel` without answers. The daemon returns the frozen
 * `{choice, choice_indices, text, fallback}` structured answer.
 */
export async function answerSessionClarification(
  workspaceId: string,
  id: string,
  requestId: string,
  body: AnswerClarificationBody,
  signal?: AbortSignal,
  computerId?: ComputerId
): Promise<AnswerClarificationResult> {
  const { data, error, response } = await apiClientFor(computerId).POST(
    "/api/workspaces/{workspace_id}/sessions/{session_id}/clarifications/{request_id}/answer",
    {
      params: {
        path: {
          workspace_id: sessionWorkspacePath(workspaceId),
          session_id: id,
          request_id: requestId,
        },
      },
      body,
      signal,
    }
  );
  if (apiRequestFailed(response, error)) {
    if (response.status === 409) {
      throw new ClarificationNotAnswerableError(id, requestId);
    }
    throwSessionRequestError(
      response,
      error,
      m.session_api_failed_to_answer_clarification_request_id_for_session(
        {
          request_id: requestId,
          id,
        },
        { locale: getLocale() }
      ),
      id
    );
  }
  const result = requireResponseData(
    data,
    response,
    m.session_api_failed_to_answer_clarification_request_id_for_session(
      {
        request_id: requestId,
        id,
      },
      { locale: getLocale() }
    )
  );
  // A restart can leave the durable continuation queue full even on a successful transport.
  if (result.outcome === "queue-full") {
    throw new SessionApiError(
      m.session_api_the_session_queue_is_full_try_again_when({}, { locale: getLocale() }),
      503,
      id
    );
  }
  return result;
}
