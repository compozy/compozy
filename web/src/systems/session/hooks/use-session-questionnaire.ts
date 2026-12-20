import { type Locale, getLocale } from "@compozy/i18n";
import { useLocale } from "@compozy/i18n/react";
import * as m from "@compozy/i18n/messages/session_actions";
import { useSelector } from "@xstate/store-react";

import { useSessionRightRegion } from "@/systems/session-panels/right-region";

import {
  ClarificationNotAnswerableError,
  SessionApiError,
} from "@/systems/session/adapters/session-api";
import {
  QUESTIONNAIRE_CANCEL_BODY,
  questionnaireFromPending,
} from "@/systems/session/lib/session-questionnaire";
import { sessionQuestionnaireStore } from "@/systems/session/stores/session-questionnaire-store";
import type { AnswerClarificationBody, ClarificationPending } from "@/systems/session/types";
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
  locale: Locale = getLocale()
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

export interface UseSessionQuestionnaireOptions {
  clarification: ClarificationPending;
  sessionId: string;
  workspaceId: string;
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
  enabled = true,
  panelAvailable = true,
  onResolved,
}: UseSessionQuestionnaireOptions) {
  const locale = useLocale();

  const answerMutation = useAnswerSessionClarification(workspaceId, sessionId);
  const region = useSessionRightRegion(panelAvailable ? sessionId : "");
  const questionnaire = questionnaireFromPending(clarification);
  const requestId = questionnaire.requestId;
  const isSending = useClarificationSendGuard(workspaceId, sessionId);
  const submission = useClarificationSubmission(workspaceId, sessionId, requestId);
  const panelOpen = panelAvailable && region.value.kind === "questions";

  const settle = () => {
    sessionQuestionnaireStore.trigger.settled({ requestId });
    onResolved?.();
  };

  const send = (body: AnswerClarificationBody) => {
    if (isSending(requestId)) return;
    // A panel that closes during submission must still settle the shared draft.
    void answerMutation.mutateAsync({ requestId, body }).then(settle, error => {
      if (isClarificationTerminalGone(error)) settle();
    });
  };

  return useSessionQuestionnaireModel({
    questionnaire,
    shortcuts: enabled,
    panelOpen,
    onOpenPanel: panelAvailable ? () => region.open("questions") : null,
    onClosePanel: () => region.close("questions"),
    onSubmit: send,
    onCancel: () => send(QUESTIONNAIRE_CANCEL_BODY),
    submitting: submission.pending,
    submittingKind: submission.pending ? submission.kind : null,
    errorMessage: retryableErrorMessage(
      submission.error,
      submission.kind,
      questionnaire.questions.length === 1,
      locale
    ),
  });
}

/** Requests this client settled, before the pending read catches up. */
export function useSettledQuestionnaires(): Readonly<Record<string, true>> {
  return useSelector(sessionQuestionnaireStore, snapshot => snapshot.context.settled);
}
