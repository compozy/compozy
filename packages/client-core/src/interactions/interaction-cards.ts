import type { components } from "@compozy/client";

import {
  PERMISSION_DECISIONS,
  permissionSubject,
  type PermissionRequest,
} from "../messages/permission-parts";
import type { PendingInteraction } from "./pending-interactions";

export type ClarifyItem = components["schemas"]["ClarifyItem"];
export type ClarificationPending = components["schemas"]["ClarificationPendingPayload"];
export type ClarificationAnswerRequest = components["schemas"]["ClarificationAnswerRequest"];

/** One choice of a permission request, in the order the agent offers it (Decision D1b). */
export interface PermissionChoice {
  readonly decision: string;
  /** Denials render with the destructive style (`_uiux.md` M8). */
  readonly destructive: boolean;
}

export interface PermissionCardModel {
  readonly requestId: string;
  readonly turnId: string;
  readonly sessionId: string;
  readonly toolId: string | null;
  readonly title: string;
  readonly description: string | null;
  /**
   * The exact command, file, or tool input (US-018.AC-1). Null when the transcript request is not
   * loaded: the pending interaction alone does not carry it.
   */
  readonly subject: string | null;
  readonly choices: readonly PermissionChoice[];
}

/** True for a choice that refuses the tool call. */
export function isDestructivePermissionChoice(decision: string): boolean {
  const normalized = decision.trim().toLowerCase();
  return (
    normalized.startsWith("reject") || normalized.startsWith("deny") || normalized === "cancel"
  );
}

/**
 * The permission card (US-018): every choice the agent offers, in the agent's order, with
 * denials marked destructive. Duplicate and blank choices drop out. An agent that advertises no
 * choices gets the four ACP decisions.
 *
 * `request` is the same ask read from the transcript (`derivePendingPermissions`). It carries the
 * tool input, so the card can show what the tool will do.
 */
export function permissionCardModel(
  interaction: PendingInteraction,
  request?: PermissionRequest | null
): PermissionCardModel {
  const offered =
    interaction.decisions && interaction.decisions.length > 0
      ? interaction.decisions
      : PERMISSION_DECISIONS;
  const seen = new Set<string>();
  const choices: PermissionChoice[] = [];
  for (const raw of offered) {
    const decision = raw.trim();
    if (decision === "" || seen.has(decision)) continue;
    seen.add(decision);
    choices.push({ decision, destructive: isDestructivePermissionChoice(decision) });
  }
  return {
    requestId: interaction.provider_request_id,
    turnId: interaction.turn_id ?? "",
    sessionId: interaction.session_id,
    toolId: interaction.tool_id?.trim() || null,
    title: interaction.title?.trim() || interaction.tool_id?.trim() || "unknown",
    description: interaction.description?.trim() || null,
    subject:
      request && request.requestId === interaction.provider_request_id
        ? permissionSubject(request)
        : null,
    choices,
  };
}

/** The approve body: exactly the released fields of the mobile operation set. */
export function permissionDecisionBody(
  card: PermissionCardModel,
  decision: string
): { request_id: string; turn_id: string; decision: string } {
  return { request_id: card.requestId, turn_id: card.turnId, decision };
}

export interface QuestionChoice {
  readonly index: number;
  readonly label: string;
  readonly description: string | null;
  readonly recommended: boolean;
}

export interface QuestionCardModel {
  readonly requestId: string;
  readonly sessionId: string;
  readonly question: string;
  readonly description: string | null;
  readonly choices: readonly QuestionChoice[];
  /** One tap on a choice answers the question. False when the choices are only for reading. */
  readonly allowsChoice: boolean;
  /** A text field shows only when the request allows free text (US-019.AC-2). */
  readonly allowsFreeText: boolean;
  /** False when neither answer form fits: the card shows "Answer on your computer". */
  readonly answerableOnPhone: boolean;
}

/** The fields of a question that the card reads: a pending clarify interaction or a clarification. */
export interface QuestionSource {
  readonly request_id?: string;
  readonly provider_request_id?: string;
  readonly session_id: string;
  readonly question?: string;
  readonly title?: string;
  readonly description?: string;
  readonly choices?: string[];
  readonly choice_descriptions?: string[];
  readonly choices_only?: boolean;
  readonly multiple?: boolean;
  readonly recommended?: number | null;
  readonly questions?: ClarifyItem[];
}

/**
 * The question card (US-019). Free text is allowed when the agent offers no choices, or when it
 * offers choices without `choices_only`.
 *
 * A phone can send only `choice_index` or `text` (`_dx.md` § Mobile Operation Set), so:
 * - A `questions` batch needs `answers`, even with one question. A phone cannot answer it.
 * - A multi-select question needs `choice_indices`. A phone can answer it only with free text.
 *
 * `multiple` is on the live clarification (`GET …/clarifications`) and not on the pending
 * interaction. Pass `clarification` when it is loaded: without it, a multi-select question looks
 * like a single choice and the computer refuses the answer with a 400.
 */
export function questionCardModel(
  source: QuestionSource,
  clarification?: ClarificationPending | null
): QuestionCardModel {
  const items = source.questions ?? [];
  const batch = items.length > 0;
  // A batch shows its question only when there is exactly one: the card has one question slot.
  const only = items.length === 1 ? items[0] : undefined;
  const requestId = source.request_id ?? source.provider_request_id ?? "";
  const live = clarification?.request_id === requestId ? clarification : undefined;
  const labels = only?.choices ?? source.choices ?? [];
  const descriptions = only?.choice_descriptions ?? source.choice_descriptions ?? [];
  const recommended = only?.recommended ?? source.recommended ?? null;
  const choicesOnly = only?.choices_only ?? source.choices_only ?? false;
  const multiple = live?.multiple ?? source.multiple ?? false;
  const choices = labels.map((label, index) => ({
    index,
    label,
    description: descriptions[index]?.trim() || null,
    recommended: recommended === index,
  }));
  const allowsChoice = !batch && !multiple && choices.length > 0;
  const allowsFreeText = !batch && (choices.length === 0 || !choicesOnly);
  return {
    requestId,
    sessionId: source.session_id,
    question: only?.question ?? source.question ?? source.title ?? "",
    description: (only?.description ?? source.description)?.trim() || null,
    choices,
    allowsChoice,
    allowsFreeText,
    answerableOnPhone: allowsChoice || allowsFreeText,
  };
}

/**
 * The answer body: one choice index or one text, the released mobile fields. Null when the
 * question does not take that answer form.
 */
export function questionAnswerBody(
  card: QuestionCardModel,
  answer: { readonly choiceIndex: number } | { readonly text: string }
): Pick<ClarificationAnswerRequest, "choice_index" | "text"> | null {
  if ("choiceIndex" in answer) {
    return card.allowsChoice && card.choices.some(choice => choice.index === answer.choiceIndex)
      ? { choice_index: answer.choiceIndex }
      : null;
  }
  const text = answer.text.trim();
  return card.allowsFreeText && text.length > 0 ? { text } : null;
}
