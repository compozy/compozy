import { type Locale } from "@compozy/i18n";
import { useLocale } from "@compozy/i18n/react";
import * as composerMessages from "@compozy/i18n/messages/composer";
import * as m from "@compozy/i18n/messages/session_actions";
import { useSelector } from "@xstate/store-react";

import type { ComputerId } from "@/lib/computer-scope";
import { useSessionRightRegion } from "@/systems/session-panels/right-region";

import {
  ClarificationNotAnswerableError,
  SessionApiError,
} from "@/systems/session/adapters/session-api";
import {
  clarificationClosure,
  type ClarificationClosure,
} from "@/systems/session/lib/clarification-outcome";
import {
  QUESTIONNAIRE_CANCEL_BODY,
  questionnaireFromPending,
} from "@/systems/session/lib/session-questionnaire";
import { sessionQuestionnaireStore } from "@/systems/session/stores/session-questionnaire-store";
import type {
  AnswerClarificationBody,
  AnswerClarificationResult,
  ClarificationPending,
} from "@/systems/session/types";
import {
  useAnswerSessionClarification,
  useClarificationSubmission,
  useClarificationSendGuard,
} from "@/systems/session/hooks/use-session-clarifications";
import { useSessionQuestionnaireModel } from "@/systems/session/hooks/use-session-questionnaire-model";

/** The question already settled (answered elsewhere, timed out, canceled) or no longer exists. */
export function isClarificationTerminalGone(error: unknown): boolean {
  if (error instanceof ClarificationNotAnswerableError) return true;
  return error instanceof SessionApiError && error.status === 404;
}

function retryableErrorMessage(
  error: unknown,
  kind: "answer" | "cancel" | null,
  single: boolean,
  locale: Locale
): string | null {
  if (error == null || isClarificationTerminalGone(error)) return null;
  // Retryable causes span 400, 503 and the network, so the copy names no single cause. Controls
  // stay enabled and the drafts stay, so a second press is the retry.
  if (kind === "cancel") {
    return single
      ? m.session_actions_couldnt_cancel_the_question_try_again({}, { locale })
      : m.session_actions_couldnt_cancel_the_questions_try_again({}, { locale });
  }
  return single
    ? m.session_actions_couldnt_send_your_answer_try_again({}, { locale })
    : m.session_actions_couldnt_send_your_answers_try_again({}, { locale });
}

/** Says why the agent does not have these answers, and that they stay here. */
function closureMessage(closure: ClarificationClosure, locale: Locale): string {
  if (closure.kind === "closed") {
    return composerMessages.composer_the_request_closed_before_your_answer({}, { locale });
  }
  return closure.answer === null
    ? composerMessages.composer_another_answer_reached_the_agent_first({}, { locale })
    : composerMessages.composer_another_answer_reached_the_agent_first_answer(
        { answer: closure.answer },
        { locale }
      );
}

export interface UseSessionQuestionnaireOptions {
  clarification: ClarificationPending;
  sessionId: string;
  workspaceId: string;
  /** Computer of the session. Absent: the computer of the window. */
  computerId?: ComputerId;
  /** Document shortcuts listen only on the focused session's own surface. */
  enabled?: boolean;
  /** The surface can open the session's Questions panel. */
  panelAvailable?: boolean;
  onResolved?: () => void;
}

/**
 * Binds one pending clarification to its questionnaire model: the shared draft, the answer and
 * cancel requests, and the session's Questions panel in the right region.
 */
export function useSessionQuestionnaire({
  clarification,
  sessionId,
  workspaceId,
  computerId,
  enabled = true,
  panelAvailable = true,
  onResolved,
}: UseSessionQuestionnaireOptions) {
  const locale = useLocale();

  const answerMutation = useAnswerSessionClarification(workspaceId, sessionId, computerId);
  const region = useSessionRightRegion(panelAvailable ? sessionId : "");
  const questionnaire = questionnaireFromPending(clarification);
  const requestId = questionnaire.requestId;
  const isSending = useClarificationSendGuard(workspaceId, sessionId, computerId);
  const submission = useClarificationSubmission(workspaceId, sessionId, requestId, computerId);
  const panelOpen = panelAvailable && region.value.kind === "questions";
  const closure = useSelector(
    sessionQuestionnaireStore,
    snapshot => snapshot.context.closed[requestId]?.closure ?? null
  );

  const settle = () => {
    sessionQuestionnaireStore.trigger.settled({ requestId });
    onResolved?.();
  };

  // An answer that the agent does not have stays with the operator, with the reason.
  const close = (reason: ClarificationClosure) =>
    sessionQuestionnaireStore.trigger.closed({
      requestId,
      sessionId,
      clarification,
      closure: reason,
    });

  const settleSent = (body: AnswerClarificationBody, result: AnswerClarificationResult) => {
    const reason = body.cancel ? null : clarificationClosure(body, result);
    if (reason) close(reason);
    else settle();
  };

  const send = (body: AnswerClarificationBody) => {
    if (closure || isSending(requestId)) return;
    // A panel that closes during submission must still settle the shared draft.
    void answerMutation.mutateAsync({ requestId, body }).then(
      result => settleSent(body, result),
      error => {
        if (!isClarificationTerminalGone(error)) return;
        if (body.cancel) settle();
        else close({ kind: "closed" });
      }
    );
  };

  return useSessionQuestionnaireModel({
    questionnaire,
    shortcuts: enabled,
    panelOpen,
    onOpenPanel: panelAvailable ? () => region.open("questions") : null,
    onClosePanel: () => region.close("questions"),
    onSubmit: send,
    onCancel: () => send(QUESTIONNAIRE_CANCEL_BODY),
    onDismiss: closure ? settle : null,
    submitting: submission.pending,
    submittingKind: submission.pending ? submission.kind : null,
    errorMessage: closure
      ? closureMessage(closure, locale)
      : retryableErrorMessage(
          submission.error,
          submission.kind,
          questionnaire.questions.length === 1,
          locale
        ),
  });
}

/** The request that closed on an unsent answer, or null. The pending read no longer has it. */
export function useClosedQuestionnaire(requestId: string): ClarificationPending | null {
  return useSelector(
    sessionQuestionnaireStore,
    snapshot => snapshot.context.closed[requestId]?.clarification ?? null
  );
}

/**
 * The questionnaires that a session shows, in order. A closed one leads, because its answers exist
 * only here. A request that this client settled hides before the pending read catches up. Right
 * after a restart, the live read can still hold a question that `earlier` also has. It shows once.
 */
export function useSessionQuestionnaireQueue(
  sessionId: string,
  live: readonly ClarificationPending[],
  earlier: readonly ClarificationPending[]
): ClarificationPending[] {
  const settled = useSelector(sessionQuestionnaireStore, snapshot => snapshot.context.settled);
  const closed = useSelector(sessionQuestionnaireStore, snapshot => snapshot.context.closed);
  const kept = Object.values(closed).flatMap(item =>
    item.sessionId === sessionId ? [item.clarification] : []
  );
  const pending = [
    ...earlier,
    ...live.filter(row => !earlier.some(({ request_id }) => request_id === row.request_id)),
  ];
  return [
    ...kept,
    ...pending.filter(
      clarification =>
        !settled[clarification.request_id] && closed[clarification.request_id] === undefined
    ),
  ];
}
