import { useSelector } from "@xstate/store-react";

import { useMediaQuery } from "@/hooks/use-media-query";

import { formatClarifyDeadline } from "../lib/clarify-event";
import {
  questionnaireAnswerBody,
  questionnaireAnswerValue,
  type Questionnaire,
  type QuestionnaireDraftAnswer,
} from "../lib/session-questionnaire";
import {
  EMPTY_QUESTIONNAIRE_DRAFT,
  sessionQuestionnaireStore,
} from "../stores/session-questionnaire-store";
import type { AnswerClarificationBody } from "../types";

/** Short viewports open the panel on the overview when the questionnaire is long. */
const SHORT_VIEWPORT = "(max-height: 879px)";
const OVERVIEW_MIN_QUESTIONS = 5;

export type QuestionnaireView = "card" | "collapsed" | "panel";

export interface UseSessionQuestionnaireModelOptions {
  questionnaire: Questionnaire;
  /** Document shortcuts (digits, Escape) listen only while this is true. */
  shortcuts: boolean;
  /** The Questions panel shows this questionnaire now. */
  panelOpen: boolean;
  /** Null hides "View all": the surface has no Questions panel. */
  onOpenPanel: (() => void) | null;
  onClosePanel: () => void;
  onSubmit: (body: AnswerClarificationBody) => void;
  onCancel: () => void;
  submitting: boolean;
  /** What is being sent now, for the status line. */
  submittingKind: "answer" | "cancel" | null;
  errorMessage: string | null;
}

/**
 * The view model of one questionnaire: draft answers, carousel position, progress, the primary
 * action and the cancel confirmation. It owns no network state; the container passes the send and
 * cancel operations in.
 */
export function useSessionQuestionnaireModel({
  questionnaire,
  shortcuts,
  panelOpen,
  onOpenPanel,
  onClosePanel,
  onSubmit,
  onCancel,
  submitting,
  submittingKind,
  errorMessage,
}: UseSessionQuestionnaireModelOptions) {
  const { requestId, questions } = questionnaire;
  const draft = useSelector(
    sessionQuestionnaireStore,
    snapshot => snapshot.context.byRequest[requestId] ?? EMPTY_QUESTIONNAIRE_DRAFT
  );
  const shortViewport = useMediaQuery(SHORT_VIEWPORT);
  const trigger = sessionQuestionnaireStore.trigger;
  const total = questions.length;
  const overview = shortViewport && total > OVERVIEW_MIN_QUESTIONS;
  const view: QuestionnaireView = panelOpen ? "panel" : draft.collapsed ? "collapsed" : "card";
  const index = Math.min(draft.index, total - 1);
  const current = questions[index] ?? questions[0]!;
  const answer: QuestionnaireDraftAnswer = draft.answers[current.key] ?? { text: "" };
  const values = questions.map(question =>
    questionnaireAnswerValue(question, draft.answers[question.key])
  );
  const count = values.filter(Boolean).length;
  const complete = count === total;
  const expanded = draft.expanded;

  const goTo = (next: number) => {
    if (next < 0 || next >= total) return;
    trigger.moved({ requestId, index: next });
  };
  const update = (next: QuestionnaireDraftAnswer) =>
    trigger.answered({ requestId, key: current.key, answer: next });
  const setConfirming = (confirming: boolean) =>
    trigger.confirmingChanged({ requestId, confirming });
  const cancel = () => {
    setConfirming(false);
    onCancel();
  };

  const nextMissing = values.findIndex((value, i) => (!expanded || i > index) && !value);
  const missing = nextMissing === -1 ? values.indexOf("") : nextMissing;
  const showNextMissing = index === total - 1 || view === "panel";
  const next = showNextMissing ? missing : index + 1;
  const showSend =
    complete || ((view !== "panel" || expanded) && count === total - 1 && !values[index]);
  const advance = () => {
    if (submitting) return;
    if (!complete) {
      if (!showSend) goTo(next);
      return;
    }
    const body = questionnaireAnswerBody(questionnaire, draft.answers);
    if (body) onSubmit(body);
  };

  return {
    questionnaire,
    mode: questionnaire.mode,
    shortcuts,
    current,
    index,
    forward: draft.forward,
    expanded,
    view,
    total,
    count,
    complete,
    values,
    answer,
    submitting,
    submittingKind,
    errorMessage,
    deadlineHint: formatClarifyDeadline(questionnaire.deadline),
    confirming: draft.confirming,
    canOpenPanel: onOpenPanel !== null,
    goTo,
    update,
    setConfirming,
    cancel,
    /** Drafts exist: confirm before discarding them. */
    requestCancel: () => (count > 0 ? setConfirming(true) : cancel()),
    collapseRow: () => trigger.rowCollapsed({ requestId }),
    setCollapsed: (collapsed: boolean) => trigger.collapsedChanged({ requestId, collapsed }),
    openPanel: () => {
      if (!onOpenPanel) return;
      trigger.panelOpened({ requestId, overview });
      onOpenPanel();
    },
    closePanel: onClosePanel,
    advance,
    canAdvance: !submitting && (!showSend || complete),
    showSend,
    action: showSend
      ? total === 1
        ? "Send answer"
        : "Send answers"
      : showNextMissing
        ? "Next unanswered"
        : "Next",
  };
}

export type SessionQuestionnaireModel = ReturnType<typeof useSessionQuestionnaireModel>;
