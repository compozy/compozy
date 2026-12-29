import {
  interactionAnswerState,
  interactionReadState,
  pendingInteractions,
  type InteractionState,
} from "@compozy/client-core";
import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_actions";
import * as apiMessages from "@compozy/i18n/messages/session_api";
import type { QueryClient } from "@tanstack/react-query";

import { normalizeComputerId, type ComputerId } from "@/lib/computer-scope";

import { approveSession } from "../adapters/session-api";
import { isSessionUnavailable, SessionApiError } from "../adapters/session-api-errors";
import { answerSessionClarification } from "../adapters/session-clarification-api";
import { fetchSessionInteraction } from "../adapters/session-interactions-api";
import { fetchSessionById } from "../adapters/session-owner-api";
import type { SessionPayload, SessionPendingInteraction } from "../types";
import { sessionAskAnswer, type SessionAskAnswer } from "./session-asks";
import { rereadSessionMutationQueries } from "./session-query-invalidation";

export interface AnswerSessionAskInput {
  /** The computer of the session. The computer of the window never replaces it. */
  computerId: ComputerId;
  sessionId: string;
  /** `SessionAsk.id`. */
  interactionId: string;
  /** `SessionAskChoice.id`. */
  choiceId: string;
}

/**
 * Why the agent did not get the answer: `closed` — the ask expired, was canceled or is gone;
 * `needs_session` — only the session can take this answer; `not_sent` — the ask can still wait,
 * so the operator can try again.
 */
export type AnswerSessionAskFailure = "closed" | "needs_session" | "not_sent";

export type AnswerSessionAskResult =
  | { outcome: "answered" }
  /** Another client answered first. `answer` is null when the daemon does not name it. */
  | { outcome: "answered_elsewhere"; answer: string | null }
  | { outcome: "failed"; reason: AnswerSessionAskFailure; message: string };

function failed(reason: AnswerSessionAskFailure, message: string): AnswerSessionAskResult {
  return { outcome: "failed", reason, message };
}

function closed(): AnswerSessionAskResult {
  return failed(
    "closed",
    m.session_actions_this_request_closed_before_your_answer({}, { locale: getLocale() })
  );
}

function notSent(error?: unknown): AnswerSessionAskResult {
  const message =
    error instanceof SessionApiError
      ? error.message
      : m.session_actions_couldnt_send_your_answer_try_again({}, { locale: getLocale() });
  return failed("not_sent", message);
}

function settledResult(state: InteractionState): AnswerSessionAskResult {
  switch (state.kind) {
    case "answered":
      return { outcome: "answered" };
    case "already-answered":
      return { outcome: "answered_elsewhere", answer: state.decision };
    case "queue-full":
      return failed(
        "not_sent",
        apiMessages.session_api_the_session_queue_is_full_try_again_when(
          {},
          { locale: getLocale() }
        )
      );
    case "pending":
      return notSent();
    case "expired":
    case "canceled":
    case "unavailable":
      return closed();
  }
}

/** The daemon refuses an ask that left its pending list. The stored outcome says what closed it. */
async function storedResult(
  session: SessionPayload,
  interactionId: string,
  computerId: ComputerId
): Promise<AnswerSessionAskResult> {
  try {
    const stored = await fetchSessionInteraction(
      session.workspace_id ?? "",
      session.id,
      interactionId,
      undefined,
      computerId
    );
    return settledResult(interactionReadState(stored));
  } catch (error) {
    return error instanceof SessionApiError && error.status === 404 ? closed() : notSent(error);
  }
}

async function sendAnswer(
  session: SessionPayload,
  ask: SessionPendingInteraction,
  answer: SessionAskAnswer,
  computerId: ComputerId
): Promise<AnswerSessionAskResult> {
  if (answer.kind === "approval") {
    const response = await approveSession(
      session.workspace_id ?? "",
      ask.session_id,
      {
        request_id: ask.provider_request_id,
        turn_id: ask.turn_id ?? "",
        decision: answer.decision,
      },
      undefined,
      computerId
    );
    return settledResult(interactionAnswerState(response ?? {}));
  }
  const response = await answerSessionClarification(
    session.workspace_id ?? "",
    ask.session_id,
    ask.provider_request_id,
    answer.body,
    undefined,
    computerId
  );
  return response.canceled ? closed() : settledResult(interactionAnswerState(response));
}

/**
 * Answers one ask outside its session, for example from the map. Each request goes to the computer
 * of the session. The first answer wins there: a later one gets a 200 with `already-resolved`, or
 * a refusal when the ask left the pending list, and both read as `answered_elsewhere` when another
 * client answered. It resolves for each failure, so the caller always has a result to show.
 */
export async function answerSessionAsk(
  queryClient: QueryClient,
  input: AnswerSessionAskInput
): Promise<AnswerSessionAskResult> {
  const computerId = normalizeComputerId(input.computerId);
  let session: SessionPayload;
  try {
    // A row on screen can be older than the ask: read the request ID and the turn now.
    session = await fetchSessionById(
      input.sessionId,
      { all_profiles: true },
      undefined,
      computerId
    );
  } catch (error) {
    return isSessionUnavailable(error) ? closed() : notSent(error);
  }

  const ask = pendingInteractions(session).find(
    item => item.interaction_id === input.interactionId
  );
  const answer = ask ? sessionAskAnswer(ask, input.choiceId) : null;
  if (ask && !answer) {
    return failed(
      "needs_session",
      m.session_actions_open_the_session_to_answer({}, { locale: getLocale() })
    );
  }

  let result: AnswerSessionAskResult;
  if (!ask || !answer) {
    result = await storedResult(session, input.interactionId, computerId);
  } else {
    try {
      result = await sendAnswer(session, ask, answer, computerId);
    } catch (error) {
      const refused =
        error instanceof SessionApiError && (error.status === 404 || error.status === 409);
      result = refused
        ? await storedResult(session, input.interactionId, computerId)
        : notSent(error);
    }
  }
  void rereadSessionMutationQueries(
    queryClient,
    session.workspace_id ?? "",
    [session.id],
    computerId
  );
  return result;
}
