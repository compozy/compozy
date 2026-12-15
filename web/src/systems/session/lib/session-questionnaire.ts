import type { AnswerClarificationBody, ClarificationPending } from "../types";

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
}

/** A pending clarification as the questionnaire renders it: one or more questions. */
export interface Questionnaire {
  requestId: string;
  mode: QuestionnaireMode;
  /** The request came as a `questions` array, so answers go back as an `answers` array. */
  batch: boolean;
  questions: readonly QuestionnaireQuestion[];
  deadline: string | null;
}

/** The operator's local draft for one question: a selected choice or written text. */
export interface QuestionnaireDraftAnswer {
  choice?: number;
  text: string;
}

/** The wire shape of one questionnaire item, before and after the contract regeneration. */
interface PendingItemFields {
  question: string;
  description?: string | null;
  choices?: readonly string[] | null;
  choices_only?: boolean | null;
  recommended?: number | null;
  choice_descriptions?: readonly string[] | null;
}

type PendingFields = ClarificationPending &
  Partial<Omit<PendingItemFields, "question">> & {
    mode?: string | null;
    questions?: readonly PendingItemFields[] | null;
  };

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
  };
}

/**
 * Reads the live pending projection. A legacy single question (no `questions` array) becomes a
 * one-question questionnaire whose answer keeps the legacy `choice_index`/`text` body.
 */
export function questionnaireFromPending(pending: ClarificationPending): Questionnaire {
  const fields = pending as PendingFields;
  const items: readonly PendingItemFields[] = fields.questions ?? [];
  const batch = items.length > 0;
  return {
    requestId: pending.request_id,
    mode: questionnaireMode(fields.mode),
    batch,
    questions: batch ? items.map(questionFromItem) : [questionFromItem(fields, 0)],
    deadline: pending.deadline ?? null,
  };
}

/** The answer a draft would send, as display text; empty when the draft answers nothing yet. */
export function questionnaireAnswerValue(
  question: QuestionnaireQuestion,
  draft: QuestionnaireDraftAnswer | undefined
): string {
  if (!draft) return "";
  if (draft.choice === undefined) return question.choicesOnly ? "" : draft.text.trim();
  return question.choices[draft.choice]?.label ?? "";
}

function itemAnswer(question: QuestionnaireQuestion, draft: QuestionnaireDraftAnswer | undefined) {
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
  if (answers.some(answer => answer === null)) return null;
  if (!questionnaire.batch) return answers[0] ?? null;
  return { answers } as AnswerClarificationBody & { answers?: unknown };
}

/** The cancel body: the daemon settles the whole request as canceled and delivers no answer. */
export const QUESTIONNAIRE_CANCEL_BODY: AnswerClarificationBody = {
  cancel: true,
} as AnswerClarificationBody & {
  cancel?: boolean;
};
