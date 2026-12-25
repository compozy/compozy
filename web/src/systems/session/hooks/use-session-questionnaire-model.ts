import { useLocale } from "@compozy/i18n/react";
import { useSelector } from "@xstate/store-react";

import { useMediaQuery } from "@/hooks/use-media-query";

import { formatClarifyDeadline } from "@/systems/session/lib/clarify-deadline";
import {
  questionnaireAnswerBody,
  questionnaireAnswerValue,
  questionnaireNavigation,
  type Questionnaire,
  type QuestionnaireDraftAnswer,
} from "@/systems/session/lib/session-questionnaire";
import {
  EMPTY_QUESTIONNAIRE_DRAFT,
  sessionQuestionnaireStore,
} from "@/systems/session/stores/session-questionnaire-store";
import type { AnswerClarificationBody } from "@/systems/session/types";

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
  /**
   * Set when the question settled without these answers. They stay readable, nothing can be sent,
   * and dismissing drops them. `errorMessage` then says why.
   */
  onDismiss?: (() => void) | null;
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
  onDismiss = null,
  submitting,
  submittingKind,
  errorMessage,
}: UseSessionQuestionnaireModelOptions) {
  const locale = useLocale();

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
  const expanded = draft.expanded;
  const { count, complete, next, action } = questionnaireNavigation(
    values,
    index,
    panelOpen,
    expanded,
    locale
  );
  const showSend = next === null;
  const closed = onDismiss !== null;
  const locked = submitting || closed;

  const goTo = (next: number) => {
    if (next < 0 || next >= total) return;
    trigger.moved({ requestId, index: next });
  };
  const update = (next: QuestionnaireDraftAnswer) => {
    if (locked) return;
    trigger.answered({ requestId, key: current.key, answer: next });
  };
  // The note of a multiple question keeps the marks the draft already carries,
  // so the note never reads a stale mark set from the render that typed it.
  const note = (text: string) => {
    if (locked) return;
    trigger.noted({ requestId, key: current.key, text });
  };
  // Marking a choice keeps the note the draft already carries, for the same
  // reason.
  const mark = (choice: number, marked: boolean) => {
    if (locked) return;
    trigger.marked({ requestId, key: current.key, choice, marked });
  };
  const setConfirming = (confirming: boolean) =>
    trigger.confirmingChanged({ requestId, confirming });
  const cancel = () => {
    setConfirming(false);
    onCancel();
  };

  const advance = () => {
    if (locked) return;
    if (next !== null) {
      goTo(next);
      return;
    }
    const body = questionnaireAnswerBody(questionnaire, draft.answers);
    if (body) onSubmit(body);
  };

  return {
    questionnaire,
    mode: questionnaire.mode,
    shortcuts: shortcuts && !closed,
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
    note,
    mark,
    submitting,
    submittingKind,
    errorMessage,
    /** The question settled without these answers. */
    closed,
    dismiss: onDismiss,
    deadlineHint: closed ? null : formatClarifyDeadline(questionnaire.deadline, locale),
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
    canAdvance: !locked && (!showSend || complete),
    showSend,
    action,
  };
}

export type SessionQuestionnaireModel = ReturnType<typeof useSessionQuestionnaireModel>;
