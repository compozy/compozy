import { questionAnswerBody, questionCardModel, questionSetBody } from "@compozy/client-core";

import type { NeedsYouEntry, QuestionAnswer } from "./needs-you-store";

export const TEXT_ANSWER_CHOICE = "text";

export function questionChoiceId(index: number): string {
  return `choice:${index}`;
}

/** Validate the whole form before the app asks the operator to confirm. */
export function prepareQuestionAnswer(entry: NeedsYouEntry, answer: QuestionAnswer) {
  const source = entry.item.interaction;
  if ("answers" in answer) {
    if (!entry.canAnswerSet || !(source.questions?.length || source.multiple)) return null;
    const body = questionSetBody(source, answer.answers);
    return body && { body, choice: "answers", text: null };
  }
  const card = questionCardModel(source);
  const body = questionAnswerBody(card, answer);
  if (!body) return null;
  if ("choiceIndex" in answer) {
    const text = card.choices.find(option => option.index === answer.choiceIndex)?.label ?? null;
    return { body, choice: questionChoiceId(answer.choiceIndex), text };
  }
  return { body, choice: TEXT_ANSWER_CHOICE, text: answer.text.trim() };
}
