import { interactionAnswerState } from "@compozy/client-core";

import type { AnswerClarificationBody, AnswerClarificationResult } from "@/systems/session/types";

/** Why a question took no answer from this client. */
export type ClarificationClosure =
  /** Another answer won; `answer` is null when the daemon does not name it. */
  | { kind: "answered-elsewhere"; answer: string | null }
  /** The question timed out, was canceled or no longer exists. */
  | { kind: "closed" };

type SentAnswer = NonNullable<AnswerClarificationBody["answers"]>[number];
type RecordedAnswer = NonNullable<AnswerClarificationResult["answers"]>[number];

/** A winning answer can be a page of text; the notice names its start. */
const RECORDED_ANSWER_MAX = 160;

function sameChoices(sent: readonly number[], recorded: readonly number[]): boolean {
  const choices = new Set(recorded);
  return sent.length === recorded.length && sent.every(choice => choices.has(choice));
}

function sameAnswer(sent: SentAnswer, recorded: RecordedAnswer): boolean {
  return (
    (sent.choice_index ?? null) === (recorded.choice ?? null) &&
    sameChoices(sent.choice_indices ?? [], recorded.choice_indices ?? []) &&
    (sent.text ?? "").trim() === (recorded.text ?? "").trim()
  );
}

/** The recorded answer is the sent one, so this send repeats an answer that already landed. */
function isRecorded(body: AnswerClarificationBody, result: AnswerClarificationResult): boolean {
  if (!body.answers) return sameAnswer(body, result);
  const recorded = result.answers ?? [];
  return (
    recorded.length === body.answers.length &&
    body.answers.every((sent, index) => {
      const winner = recorded[index];
      return winner !== undefined && sameAnswer(sent, winner);
    })
  );
}

function clipped(answer: string | null): string | null {
  const line = answer?.replaceAll(/\s+/g, " ").trim() ?? "";
  if (line.length === 0) return null;
  return line.length > RECORDED_ANSWER_MAX
    ? `${line.slice(0, RECORDED_ANSWER_MAX).trimEnd()}…`
    : line;
}

/**
 * Reads what the daemon did with an answer. The first answer wins and a later one still gets a 200,
 * so a success is not a delivery. Null means the agent has this answer.
 */
export function clarificationClosure(
  body: AnswerClarificationBody,
  result: AnswerClarificationResult
): ClarificationClosure | null {
  const state = interactionAnswerState(result);
  if (state.kind === "answered") return null;
  if (state.kind !== "already-answered" || result.canceled) return { kind: "closed" };
  if (isRecorded(body, result)) return null;
  return { kind: "answered-elsewhere", answer: clipped(state.decision) };
}
