import type { components } from "@compozy/client";

import {
  ACP_PERMISSION_DECISIONS,
  permissionSubject,
  type IncompletePermission,
  type PermissionRequest,
} from "../messages/permission-parts";
import {
  isPermissionOfInteraction,
  pendingInteractionPermission,
  type PendingInteraction,
} from "./pending-interactions";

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
  /** The request that the card shows: the one of the transcript, or else the pending row. */
  readonly request: PermissionRequest;
  /** Present when the card cannot show the full action. It then offers no choice that allows it. */
  readonly incomplete: IncompletePermission | null;
  /** The exact command, file, or tool input (US-018.AC-1). Null when nothing names the action. */
  readonly subject: string | null;
  readonly choices: readonly PermissionChoice[];
}

/** Format only simple keys. Preserve paths and other structured identifiers. */
export function permissionFieldLabel(key: string): string {
  if (!/^[a-zA-Z][a-zA-Z0-9_-]*$/.test(key)) return key;
  const words = key
    .replace(/[_-]+/g, " ")
    .replace(
      /([a-z0-9])([A-Z][a-z])/g,
      (_, left: string, right: string) => `${left} ${right.toLowerCase()}`
    );
  return words.charAt(0).toUpperCase() + words.slice(1);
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
 * complete tool input. Without it, a row that hides a part of the action offers only denials.
 */
export function permissionCardModel(
  interaction: PendingInteraction,
  request?: PermissionRequest | null
): PermissionCardModel {
  const offered =
    interaction.decisions && interaction.decisions.length > 0
      ? interaction.decisions
      : ACP_PERMISSION_DECISIONS;
  const loaded = request && isPermissionOfInteraction(request, interaction) ? request : null;
  const asked = loaded ?? pendingInteractionPermission(interaction);
  const incomplete = asked.incomplete ?? null;
  const seen = new Set<string>();
  const choices: PermissionChoice[] = [];
  for (const raw of offered) {
    const decision = raw.trim();
    if (decision === "" || seen.has(decision)) continue;
    seen.add(decision);
    const destructive = isDestructivePermissionChoice(decision);
    if (destructive || !incomplete) choices.push({ decision, destructive });
  }
  return {
    requestId: interaction.provider_request_id,
    turnId: interaction.turn_id ?? "",
    sessionId: interaction.session_id,
    toolId: interaction.tool_id?.trim() || null,
    title: interaction.title?.trim() || interaction.tool_id?.trim() || "unknown",
    description: interaction.description?.trim() || null,
    request: asked,
    incomplete,
    subject: permissionSubject(asked),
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
 * On a computer without mobile_answers.v1 the phone can send only `choice_index` or `text`, so:
 * - A `questions` batch needs `answers`, even with one question. A phone cannot answer it.
 * - A multi-select question needs `choice_indices`. A phone can answer it only with free text.
 *
 * Older pending interactions omit `multiple`. Use the live clarification when available.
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

/** One step of a request from a computer with mobile_answers.v1. */
export interface QuestionStep extends QuestionCardModel {
  readonly multiple: boolean;
}

export type StepAnswer = { choiceIndex: number } | { choiceIndices: number[] } | { text: string };

export function questionSteps(source: QuestionSource): QuestionStep[] {
  const items = source.questions?.length ? source.questions : [source];
  return items.map(item => ({
    ...questionCardModel({ ...item, session_id: source.session_id, multiple: false }),
    multiple: item.multiple === true,
  }));
}

export function stepAnswerBody(step: QuestionStep, answer?: StepAnswer) {
  if (!answer) return null;
  if ("choiceIndices" in answer) {
    const indices = answer.choiceIndices;
    if (!step.multiple || indices.length === 0 || new Set(indices).size !== indices.length)
      return null;
    if (
      indices.some(index => !Number.isInteger(index) || index < 0 || index >= step.choices.length)
    )
      return null;
    return { choice_indices: [...indices].sort((a, b) => a - b) };
  }
  if ("choiceIndex" in answer && step.multiple) return null;
  return questionAnswerBody(step, answer);
}

/** A group of one still uses answers. No partial or mixed answer reaches the transport. */
export function questionSetBody(
  source: QuestionSource,
  answers: readonly (StepAnswer | undefined)[]
): ClarificationAnswerRequest | null {
  const steps = questionSteps(source);
  if (answers.length !== steps.length) return null;
  const items: NonNullable<ClarificationAnswerRequest["answers"]> = [];
  for (const [index, step] of steps.entries()) {
    const body = stepAnswerBody(step, answers[index]);
    if (!body) return null;
    items.push(body);
  }
  return source.questions?.length ? { answers: items } : (items[0] ?? null);
}
