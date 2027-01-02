import {
  isAllowPermissionDecision,
  isReachRequest,
  normalizePermissionDecision,
  PERMISSION_INTERACTION_KIND,
  QUESTION_INTERACTION_KIND,
  pendingInteractions,
  permissionDecisionOptions,
  questionSetBody,
  questionSteps,
  type IncompletePermission,
} from "@compozy/client-core";
import { getLocale, type Locale } from "@compozy/i18n";
import * as terminalMessages from "@compozy/i18n/messages/terminal";
import * as m from "@compozy/i18n/messages/transcript_cards";

import { normalizeComputerId, type ComputerId } from "@/lib/computer-scope";

import type {
  AnswerClarificationBody,
  PermissionDecision,
  SessionPayload,
  SessionPendingInteraction,
} from "../types";
import { pendingReachTitle } from "./reach-place";
import { sessionAskAction } from "./session-ask-action";

/** The most choices that a compact surface, such as a map card, offers for one ask. */
export const SESSION_ASK_CHOICE_LIMIT = 3;

/** A browser sign-in is stored as a question, but only the Browser can answer it. */
export const BROWSER_SIGN_IN_TOOL = "compozy__browser_request_login";

export interface SessionAskChoice {
  id: string;
  label: string;
}

/** One ask of one session that waits for the operator, on the computer that runs the session. */
export interface SessionAsk {
  /** The stored interaction ID. It stays the same across reads and is unique on its computer. */
  id: string;
  computerId: ComputerId;
  sessionId: string;
  kind: "approval" | "question";
  title: string;
  createdAt: string;
  /** The full action of an approval. Absent when the title says it all. */
  action?: string;
  /** Present when the ask does not show the full action. Its choices then only reject it. */
  incomplete?: IncompletePermission;
  /** Absent when only the session can take the answer: a form, free text or too many choices. */
  choices?: readonly SessionAskChoice[];
}

/** What one choice sends to the daemon. */
export type SessionAskAnswer =
  | { kind: "approval"; decision: PermissionDecision }
  | { kind: "question"; body: AnswerClarificationBody };

/**
 * Both once-only decisions, or none. A remembered decision also covers later requests, so the
 * operator makes it in the session, next to the facts of the request. A reach question has its own
 * three answers, and none of them outlives the session. An incomplete action can only be rejected.
 */
function approvalChoices(
  ask: SessionPendingInteraction,
  locale: Locale
): SessionAskChoice[] | undefined {
  const answers = onceOnlyChoices(ask, locale);
  if (!sessionAskAction(ask).incomplete) return answers;
  return answers?.filter(answer => !isAllowPermissionDecision(answer.id));
}

function onceOnlyChoices(
  ask: SessionPendingInteraction,
  locale: Locale
): SessionAskChoice[] | undefined {
  const offered = permissionDecisionOptions({ supportedDecisions: ask.decisions });
  if (isReachRequest({ supportedDecisions: ask.decisions })) {
    const answers: SessionAskChoice[] = [
      { id: "allow-once", label: m.transcript_cards_allow_once({}, { locale }) },
      { id: "allow-session", label: m.transcript_cards_allow_for_this_session({}, { locale }) },
      { id: "reject-always", label: m.transcript_cards_reject({}, { locale }) },
    ];
    return answers.every(answer => offered.some(decision => decision === answer.id))
      ? answers
      : undefined;
  }
  if (!offered.includes("allow-once") || !offered.includes("reject-once")) return undefined;
  return [
    { id: "allow-once", label: m.transcript_cards_allow_once({}, { locale }) },
    { id: "reject-once", label: terminalMessages.terminal_dont_allow({}, { locale }) },
  ];
}

/**
 * The choices of one question that takes nothing else. The ID of a choice is its zero-based index.
 * A form, or a question that also takes free text, needs the fields of its session.
 */
function questionChoices(ask: SessionPendingInteraction): SessionAskChoice[] | undefined {
  if (ask.tool_id === BROWSER_SIGN_IN_TOOL) return undefined;
  if (ask.questions?.length) return undefined;
  const [step] = questionSteps(ask);
  if (!step || step.multiple || step.allowsFreeText) return undefined;
  if (step.choices.length === 0 || step.choices.length > SESSION_ASK_CHOICE_LIMIT) return undefined;
  return step.choices.map(choice => ({ id: String(choice.index), label: choice.label }));
}

function askKind(ask: SessionPendingInteraction): SessionAsk["kind"] | null {
  if (ask.kind === PERMISSION_INTERACTION_KIND) return "approval";
  return ask.kind === QUESTION_INTERACTION_KIND ? "question" : null;
}

function sessionAskChoices(
  ask: SessionPendingInteraction,
  locale: Locale
): SessionAskChoice[] | undefined {
  switch (askKind(ask)) {
    case "approval":
      return approvalChoices(ask, locale);
    case "question":
      return questionChoices(ask);
    case null:
      return undefined;
  }
}

/** Approvals first, because they always stop the agent. Then the oldest ask first. */
function compareAsks(left: SessionAsk, right: SessionAsk): number {
  if (left.kind !== right.kind) return left.kind === "approval" ? -1 : 1;
  return (
    Date.parse(left.createdAt) - Date.parse(right.createdAt) || left.id.localeCompare(right.id)
  );
}

/**
 * The asks of one session row that wait for the operator. `computerId` is the computer that sent
 * the row. Absent, the row names it, and a row without a name is of this computer.
 */
export function sessionAsks(
  session: Pick<SessionPayload, "computerId" | "pending_interactions">,
  computerId?: ComputerId,
  locale: Locale = getLocale()
): SessionAsk[] {
  const owner = normalizeComputerId(computerId ?? session.computerId);
  const asks: SessionAsk[] = [];
  for (const ask of pendingInteractions(session)) {
    const kind = askKind(ask);
    if (!kind) continue;
    const choices = sessionAskChoices(ask, locale);
    const action = kind === "approval" ? sessionAskAction(ask) : null;
    asks.push({
      id: ask.interaction_id,
      computerId: owner,
      sessionId: ask.session_id,
      kind,
      title:
        pendingReachTitle(ask, locale) ||
        ask.title?.trim() ||
        ask.questions?.[0]?.question ||
        ask.tool_id ||
        "",
      createdAt: ask.created_at,
      ...(action?.text ? { action: action.text } : {}),
      ...(action?.incomplete ? { incomplete: action.incomplete } : {}),
      ...(choices ? { choices } : {}),
    });
  }
  return asks.sort(compareAsks);
}

/** The answer that one offered choice sends. Null when the ask does not offer that choice. */
export function sessionAskAnswer(
  ask: SessionPendingInteraction,
  choiceId: string
): SessionAskAnswer | null {
  const offered = sessionAskChoices(ask, getLocale())?.some(choice => choice.id === choiceId);
  if (!offered) return null;
  if (askKind(ask) === "approval") {
    const decision = normalizePermissionDecision(choiceId);
    return decision && { kind: "approval", decision };
  }
  const body = questionSetBody(ask, [{ choiceIndex: Number(choiceId) }]);
  return body ? { kind: "question", body } : null;
}
