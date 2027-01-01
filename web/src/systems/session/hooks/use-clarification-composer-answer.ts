import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_actions";
import { useLocale } from "@compozy/i18n/react";
import { useState } from "react";

import type { ComputerId } from "@/lib/computer-scope";
import { SessionApiError } from "@/systems/session/adapters/session-api";
import {
  clarificationClosure,
  type ClarificationClosure,
} from "@/systems/session/lib/clarification-outcome";
import { SessionBusyInputRefusalError } from "@/systems/session/lib/session-busy-input-refusal";
import { questionnaireFromPending } from "@/systems/session/lib/session-questionnaire";
import type {
  AnswerClarificationResult,
  ClarificationPending,
  SessionBusyInputDraft,
  SessionBusyInputHandler,
} from "@/systems/session/types";
import { isClarificationTerminalGone } from "@/systems/session/hooks/use-session-questionnaire";
import { useEarlierQuestions } from "@/systems/session/hooks/use-earlier-questions";
import {
  useAnswerSessionClarification,
  useClarificationSendGuard,
  useSessionClarifications,
} from "@/systems/session/hooks/use-session-clarifications";

export interface UseClarificationComposerAnswerOptions {
  enabled?: boolean;
  /** A read-only surface renders no composer, so it reads nothing. */
  readOnly?: boolean;
  /** The composer takes busy sends at all; without them nothing is routed here. */
  allowBusyInput?: boolean;
  /** A stopping turn cancels its question, so a send then is the operator's follow-up. */
  stopPhase?: string;
  sessionId: string;
  /** Absent for hosts without a workspace: nothing is read and sends pass through. */
  workspaceId?: string;
  /** Computer of the session. Absent: the computer of the window. */
  computerId?: ComputerId;
}

/**
 * A blocking single question takes a composer send as its written answer. A questionnaire needs
 * every answer at once, and an optional question leaves the agent working, so a send to either
 * stays an ordinary steer or queue.
 */
function composerAnswerable(clarification: ClarificationPending): boolean {
  const questionnaire = questionnaireFromPending(clarification);
  if (questionnaire.mode !== "blocking" || questionnaire.batch) {
    return false;
  }
  // A multiple question that only accepts listed choices cannot take a loose text
  // answer; the dock owns it, so the composer must not offer the shortcut.
  return !(clarification.multiple === true && clarification.choices_only === true);
}

/** Re-reads after a settled question before the send stops chasing the agent's next one. */
const NEXT_QUESTION_ATTEMPTS = 3;

function isAbortError(error: unknown): boolean {
  return (
    typeof error === "object" && error !== null && "name" in error && error.name === "AbortError"
  );
}

function refusal(message: string, draft: SessionBusyInputDraft): SessionBusyInputRefusalError {
  return new SessionBusyInputRefusalError({
    attachmentCount: draft.attachments.length,
    code: "not_delivered",
    message,
  });
}

/** Names what settled the question first; the draft stays in the composer. */
function closureMessage(closure: ClarificationClosure, locale: Locale): string {
  if (closure.kind === "closed") {
    return m.session_actions_the_question_closed_before_your_answer_arrived({}, { locale });
  }
  return closure.answer === null
    ? m.session_actions_another_answer_reached_the_agent_first({}, { locale })
    : m.session_actions_another_answer_reached_the_agent_first_answer(
        { answer: closure.answer },
        { locale }
      );
}

/**
 * Routes a main-composer send to the session's pending clarification (#1821).
 *
 * While the agent waits on a question, its turn cannot reach the next step that
 * would take a steer or end so a queued prompt can run. So a steer or queue
 * send becomes the question's free-text answer instead, through the same
 * answer endpoint as the dock, and the turn resumes at once. A question that
 * settled first hands the send to the next pending question, or, when none
 * remains, to the original steer or queue. Interrupt keeps its own meaning: it
 * cancels the turn, which cancels the question.
 */
export function useClarificationComposerAnswer({
  enabled = true,
  readOnly = false,
  allowBusyInput = true,
  stopPhase = "idle",
  sessionId,
  workspaceId = "",
  computerId,
}: UseClarificationComposerAnswerOptions) {
  const locale = useLocale();

  const clarifications = useSessionClarifications(workspaceId, sessionId, {
    enabled: enabled && !readOnly,
    computerId,
  });
  // No turn waits on a question from before a restart, so a message runs as a message. The live
  // read can hold that question until it reads again.
  const earlier = useEarlierQuestions(workspaceId, sessionId, computerId);
  const takesText = (clarification: ClarificationPending) =>
    composerAnswerable(clarification) &&
    !earlier.some(({ request_id }) => request_id === clarification.request_id);
  const isSending = useClarificationSendGuard(workspaceId, sessionId, computerId);
  const answerMutation = useAnswerSessionClarification(workspaceId, sessionId, computerId);
  const routable = enabled && !readOnly && allowBusyInput && stopPhase !== "stopping";
  // Answers whose acknowledgment was lost, by request id. A later send of the same text replays
  // that answer: when the question settled meanwhile, it was that answer landing, never a prompt.
  const [unconfirmedAnswers, setUnconfirmedAnswers] = useState<ReadonlyMap<string, string>>(
    () => new Map()
  );
  const recordUnconfirmed = (requestId: string, text: string | null) =>
    setUnconfirmedAnswers(previous => {
      const next = new Map(previous);
      if (text === null) next.delete(requestId);
      else next.set(requestId, text);
      return next;
    });
  // A failed re-read keeps the last known question: a send still takes the answer path, which
  // re-reads before it lets anything through, so a waiting question is never bypassed.
  // A multiple question that only accepts listed choices cannot take a loose text answer;
  // the dock owns it, so the composer must not offer the answer-by-text shortcut.
  const pending: ClarificationPending | null = routable
    ? (clarifications.data?.find(takesText) ?? null)
    : null;

  /** The live question after a re-read; `null` when none waits any more. */
  const rereadPending = async (): Promise<ClarificationPending | null> => {
    const reread = await clarifications.refetch({ throwOnError: true });
    return reread.data?.find(takesText) ?? null;
  };

  /** Answers `requestId`; `false` when that question settled before the answer landed. */
  const answer = async (
    requestId: string,
    text: string,
    draft: SessionBusyInputDraft
  ): Promise<boolean> => {
    if (isSending(requestId)) {
      throw refusal(
        m.session_actions_a_response_to_this_question_is_already_being({}, { locale }),
        draft
      );
    }
    const body = { text };
    let result: AnswerClarificationResult;
    try {
      result = await answerMutation.mutateAsync({ requestId, body });
    } catch (error) {
      if (isClarificationTerminalGone(error)) {
        recordUnconfirmed(requestId, null);
        return unconfirmedAnswers.get(requestId) === text;
      }
      if (isAbortError(error)) throw error;
      if (error instanceof SessionApiError && error.status === 400) {
        throw refusal(
          m.session_actions_the_agents_question_only_accepts_a_listed_choice({}, { locale }),
          draft
        );
      }
      // Admission is unknown (transport, 5xx): the live projection says whether it landed.
      // A question still waiting proves the answer missed it; a gone one may have taken it or
      // settled another way, so the draft stays and a resend replays this answer.
      const live = await rereadPending().catch(() => undefined);
      if (live?.request_id === requestId) {
        throw refusal(
          m.session_actions_couldnt_send_your_answer_to_the_agents_question({}, { locale }),
          draft
        );
      }
      recordUnconfirmed(requestId, text);
      throw refusal(
        m.session_actions_couldnt_confirm_your_answer_reached_the_agents_question({}, { locale }),
        draft
      );
    }
    recordUnconfirmed(requestId, null);
    const closure = clarificationClosure(body, result);
    if (closure === null) return true;
    // A replay without a named winner is the earlier send of this same text.
    const replayed =
      closure.kind === "answered-elsewhere" &&
      closure.answer === null &&
      unconfirmedAnswers.get(requestId) === text;
    if (replayed) return true;
    throw refusal(closureMessage(closure, locale), draft);
  };

  const answering = (
    handler: SessionBusyInputHandler | undefined
  ): SessionBusyInputHandler | undefined => {
    if (!handler || !routable || (!pending && unconfirmedAnswers.size === 0)) return handler;
    return async draft => {
      const resent = [...unconfirmedAnswers].find(
        ([, text]) => text === draft.message.trim() && draft.attachments.length === 0
      );
      if (resent && (await answer(resent[0], resent[1], draft))) return;
      if (!pending) return handler(draft);
      if (draft.attachments.length > 0) {
        throw refusal(
          m.session_actions_an_answer_to_the_agents_question_cant_carry({}, { locale }),
          draft
        );
      }
      const text = draft.message.trim();
      if (text.length === 0) return handler(draft);
      if (await answer(pending.request_id, text, draft)) return;
      // The docked question settled first (answered in the dock, timed out): the next one in
      // line still blocks the turn, so it takes this answer. The send goes out as steer or queue
      // only once a read proves no question waits.
      let settled = pending.request_id;
      for (let attempt = 0; attempt < NEXT_QUESTION_ATTEMPTS; attempt += 1) {
        const next = await rereadPending().catch(() => {
          throw refusal(
            m.session_actions_couldnt_check_the_agents_question_try_again({}, { locale }),
            draft
          );
        });
        if (!next) return handler(draft);
        if (next.multiple === true && next.choices_only === true) {
          throw refusal(
            m.session_actions_the_agents_question_only_accepts_listed_choices_answer(
              {},
              { locale }
            ),
            draft
          );
        }
        if (next.request_id !== settled && (await answer(next.request_id, text, draft))) return;
        settled = next.request_id;
      }
      throw refusal(
        m.session_actions_the_agents_questions_kept_changing_try_again({}, { locale }),
        draft
      );
    };
  };

  return {
    pending,
    answering,
    placeholder: pending
      ? m.session_actions_type_here_to_answer_the_agents_question({}, { locale })
      : undefined,
  };
}
