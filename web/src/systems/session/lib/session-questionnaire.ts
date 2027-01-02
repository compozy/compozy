import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/composer_states";
import type { AnswerClarificationBody, ClarificationPending } from "@/systems/session/types";

/** `blocking` stops the agent until the operator answers; `nonblocking` lets it keep working. */
export type QuestionnaireMode = "blocking" | "nonblocking";

export interface QuestionnaireChoice {
  label: string;
  /** The agent's one-line explanation of the choice. */
  detail?: string;
  recommended: boolean;
}

export interface QuestionnaireQuestion {
  /** Stable within one request: the zero-based question position. */
  key: string;
  title: string;
  description?: string;
  choices: readonly QuestionnaireChoice[];
  /** The operator can only pick a listed choice. Always false for a question without choices. */
  choicesOnly: boolean;
  /** The operator answers with a set of choices instead of one. */
  multiple: boolean;
  /** Provider choices dropped for exceeding the choice cap; the excess is explained to the operator. */
  truncatedChoices: number;
}

/** A pending clarification as the questionnaire renders it: one or more questions. */
export interface Questionnaire {
  requestId: string;
  mode: QuestionnaireMode;
  /** The request came as a `questions` array, so answers go back as an `answers` array. */
  batch: boolean;
  questions: readonly QuestionnaireQuestion[];
  deadline: string | null;
  /** The agent asked before a restart. The answer starts the session again. */
  askedBeforeRestart: boolean;
}

/** The operator's local draft for one question: a selected choice or written text. */
export interface QuestionnaireDraftAnswer {
  choice?: number;
  /** The marked choices of a multiple question, in the operator's marking order. */
  choices?: number[];
  text: string;
}

type PendingItemFields = NonNullable<ClarificationPending["questions"]>[number];

export function questionnaireMode(mode: string | null | undefined): QuestionnaireMode {
  return mode === "nonblocking" ? "nonblocking" : "blocking";
}

function questionFromItem(item: PendingItemFields, index: number): QuestionnaireQuestion {
  const labels = item.choices ?? [];
  const details = item.choice_descriptions ?? [];
  const description = item.description?.trim();
  return {
    key: String(index),
    title: item.question,
    ...(description ? { description } : {}),
    choices: labels.map((label, choice) => {
      const detail = details[choice]?.trim();
      return {
        label,
        ...(detail ? { detail } : {}),
        recommended: item.recommended === choice,
      };
    }),
    choicesOnly: labels.length > 0 && item.choices_only === true,
    multiple: item.multiple === true,
    truncatedChoices: item.truncated_choices ?? 0,
  };
}

/**
 * Reads the live pending projection. A legacy single question (no `questions` array) becomes a
 * one-question questionnaire whose answer keeps the legacy `choice_index`/`text` body.
 */
export function questionnaireFromPending(pending: ClarificationPending): Questionnaire {
  const items = pending.questions ?? [];
  const batch = items.length > 0;
  const legacy = questionFromItem(pending, 0);
  if (!batch) {
    // A legacy single question carries the projection's own multi-select flags.
    return {
      requestId: pending.request_id,
      mode: questionnaireMode(pending.mode),
      batch,
      questions: [
        {
          ...legacy,
          multiple: pending.multiple === true,
          truncatedChoices: pending.truncated_choices ?? 0,
        },
      ],
      deadline: pending.deadline ?? null,
      askedBeforeRestart: pending.askedBeforeRestart === true,
    };
  }
  return {
    requestId: pending.request_id,
    mode: questionnaireMode(pending.mode),
    batch,
    questions: items.map(questionFromItem),
    deadline: pending.deadline ?? null,
    askedBeforeRestart: pending.askedBeforeRestart === true,
  };
}

/** The answer a draft would send, as display text; empty when the draft answers nothing yet. */
export function questionnaireAnswerValue(
  question: QuestionnaireQuestion,
  draft: QuestionnaireDraftAnswer | undefined
): string {
  if (!draft) return "";
  if (question.multiple) {
    // A multiple question reads as the marked labels, so the operator sees the
    // set they picked rather than one label.
    const labels: string[] = [];
    for (const index of markedChoices(question, draft)) {
      const label = question.choices[index]?.label ?? "";
      if (label !== "") labels.push(label);
    }
    return labels.join(", ");
  }
  if (draft.choice === undefined) return question.choicesOnly ? "" : draft.text.trim();
  return question.choices[draft.choice]?.label ?? "";
}

/** The marked choices of a multiple question, in the operator's marking order. */
export function markedChoices(
  question: QuestionnaireQuestion,
  draft: QuestionnaireDraftAnswer | undefined
): number[] {
  if (!question.multiple || !draft?.choices) return [];
  return draft.choices.filter(
    index => Number.isInteger(index) && index >= 0 && index < question.choices.length
  );
}

/** The final unanswered field shows Send, disabled until the user fills it in.
 * In the panel overview, take the operator to the first missing answer instead.
 */
export function questionnaireNavigation(
  values: readonly string[],
  index: number,
  inPanel: boolean,
  expanded: boolean,
  locale: Locale = getLocale()
) {
  const total = values.length;
  const count = values.filter(Boolean).length;
  const complete = count === total;
  if (complete || ((!inPanel || expanded) && count === total - 1 && !values[index])) {
    return {
      count,
      complete,
      next: null,
      action:
        total === 1
          ? m.composer_states_send_answer({}, { locale })
          : m.composer_states_send_answers({}, { locale }),
    };
  }
  if (!inPanel && index < total - 1) {
    return { count, complete, next: index + 1, action: m.composer_states_next({}, { locale }) };
  }
  const following = values.findIndex(
    (value, position) => !value && (!expanded || position > index)
  );
  const next = following === -1 ? values.indexOf("") : following;
  return { count, complete, next, action: m.composer_states_next_unanswered({}, { locale }) };
}

function itemAnswer(question: QuestionnaireQuestion, draft: QuestionnaireDraftAnswer | undefined) {
  if (question.multiple) {
    const marked = markedChoices(question, draft);
    const text = draft?.text.trim() ?? "";
    // A multiple question that only accepts listed choices refuses the note.
    if (marked.length > 0) {
      // The marked set travels with the operator's own note, so both parts of
      // the answer reach the daemon.
      return text && !question.choicesOnly
        ? { choice_indices: marked, text }
        : { choice_indices: marked };
    }
    // A multiple question that allows free text accepts the note alone, for a
    // "none of the options" answer.
    return text && !question.choicesOnly ? { text } : null;
  }
  if (draft?.choice !== undefined && question.choices[draft.choice]) {
    return { choice_index: draft.choice };
  }
  const text = questionnaireAnswerValue(question, draft);
  return text ? { text } : null;
}

/**
 * The answer body for a complete questionnaire, or `null` while any question is unanswered: the
 * daemon accepts every answer at once or none. A legacy single question keeps the old body.
 */
export function questionnaireAnswerBody(
  questionnaire: Questionnaire,
  drafts: Readonly<Record<string, QuestionnaireDraftAnswer>>
): AnswerClarificationBody | null {
  const answers = questionnaire.questions.map(question =>
    itemAnswer(question, drafts[question.key])
  );
  if (!answers.every(answer => answer !== null)) return null;
  if (!questionnaire.batch) return answers[0] ?? null;
  return { answers };
}

/** The cancel body: the daemon settles the whole request as canceled and delivers no answer. */
export const QUESTIONNAIRE_CANCEL_BODY: AnswerClarificationBody = {
  cancel: true,
};
