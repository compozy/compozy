import {
  type DecisionAgent,
  isAllowPermissionDecision,
  isReachRequest,
  type PermissionRequest,
  primaryPermissionSubject,
  reachQuestion,
  type ReachQuestion,
} from "@compozy/client-core";
import { type Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/transcript_status";
/**
 * One-line decision copy for a permission receipt.
 *
 * Terminal asks speak the board's register (command, project + agent, did not
 * run). Generic tools keep the tool name and never claim a command they do not
 * have. Allow-always is a remembered project+agent grant, not a session grant. A
 * reach question leads with the place, and its rejection lasts for the session.
 *
 * Who decided comes from the daemon's resolved interaction row, never from the
 * transcript part: "by you" only when an operator surface answered, the recorded names of
 * the agent and its computer for a native approval from another session, "another agent" when
 * the record has no names or hides them, "timed out" when nobody
 * answered, "by the runtime" when the row names the runtime (`provider`, `system`), the
 * exception or permission level for `rule` and `policy`, a repeat for `repeat_denied`,
 * and a neutral lead when no evidence names an actor. The runtime lead never says
 * whether a question was shown: `provider` is also the daemon's fallback actor.
 */

import { terminalPermissionDetail } from "@/systems/terminal/parts";

import type { PermissionDecision } from "../adapters/session-api";
import type { PermissionDecisionActor } from "./session-pending-interactions";

export type PermissionReceiptTone = "allowed" | "rejected";

export interface PermissionReceiptCopy {
  tone: PermissionReceiptTone;
  prefix: string;
  join: string;
  subject: string | null;
  suffix: string;
}

interface TerminalPermissionDescriptor {
  kind: "exec" | "open";
  subject: string | null;
  verb: "run" | "open";
}

function terminalPermissionDescriptor(
  permission: PermissionRequest
): TerminalPermissionDescriptor | null {
  const reach = reachQuestion(permission);
  // A reach request without its input names no terminal action.
  if (!reach && isReachRequest(permission)) return null;
  const { toolId, toolName, toolInput } = reach?.action ?? permission;
  const detail = terminalPermissionDetail(toolId ?? toolName, toolInput);
  if (!detail) return null;
  if (detail.kind === "exec") {
    return { kind: "exec", subject: detail.command, verb: "run" };
  }
  return { kind: "open", subject: detail.title, verb: "open" };
}

function unsupportedDecision(decision: PermissionDecision): never {
  throw new Error(`unsupported permission decision: ${decision}`);
}

/** How long the decision holds, or null when it covers one request. */
function decisionScope(
  permission: PermissionRequest,
  decision: PermissionDecision,
  locale: Locale
): string | null {
  if (
    decision === "allow-session" ||
    (decision === "reject-always" && isReachRequest(permission))
  ) {
    return m.transcript_status_for_this_session({}, { locale });
  }
  return decision === "allow-always" || decision === "reject-always"
    ? m.transcript_status_for_this_project_and_this_agent({}, { locale })
    : null;
}

/** The agent and its computer in one phrase. An agent of this computer has no computer name. */
function agentPhrase({ agent, computer }: DecisionAgent, locale: Locale): string {
  const name = agent ?? m.transcript_status_unnamed_agent({}, { locale });
  return computer
    ? m.transcript_status_agent_on_computer({ agent: name, computer }, { locale })
    : name;
}

/**
 * The sentence lead that carries the outcome and its provenance. An allow by you or
 * by nobody in particular stays the bare "Allowed" the board authored; a refusal
 * names you only when the daemon says an operator answered.
 */
function decisionLead(
  decision: PermissionDecision,
  actor: PermissionDecisionActor,
  agent: DecisionAgent | null,
  locale: Locale
): string {
  if (isAllowPermissionDecision(decision)) {
    switch (actor) {
      case "agent":
        return agent
          ? m.transcript_status_allowed_by_agent({ agent: agentPhrase(agent, locale) }, { locale })
          : m.transcript_status_allowed_by_another_agent({}, { locale });
      case "runtime":
        return m.transcript_status_allowed_by_the_runtime({}, { locale });
      case "rule":
        return m.transcript_status_allowed_by_an_exception({}, { locale });
      case "policy":
        return m.transcript_status_allowed_by_the_permission_level({}, { locale });
      default:
        return m.transcript_status_allowed({}, { locale });
    }
  }
  switch (actor) {
    case "you":
      return m.transcript_status_not_allowed_by_you({}, { locale });
    case "agent":
      return agent
        ? m.transcript_status_not_allowed_by_agent(
            { agent: agentPhrase(agent, locale) },
            { locale }
          )
        : m.transcript_status_not_allowed_by_another_agent({}, { locale });
    case "runtime":
      return m.transcript_status_not_allowed_by_the_runtime({}, { locale });
    case "timeout":
      return m.transcript_status_timed_out_before_anyone_answered({}, { locale });
    case "repeat":
      return m.transcript_status_not_allowed_again_the_same_request_was_already({}, { locale });
    case "rule":
      return m.transcript_status_not_allowed_by_an_exception({}, { locale });
    case "policy":
      return m.transcript_status_not_allowed_by_the_permission_level({}, { locale });
    default:
      return m.transcript_status_not_allowed({}, { locale });
  }
}

export function permissionReceiptCopy(
  permission: PermissionRequest,
  decision: PermissionDecision,
  actor: PermissionDecisionActor = "unknown",
  locale: Locale,
  paired = false,
  /** The name of the place in a reach question. The words of the daemon stand in for it. */
  place?: string | null,
  /** The names behind the actor `agent`. */
  agent: DecisionAgent | null = null
): PermissionReceiptCopy {
  switch (decision) {
    case "allow-once":
    case "allow-session":
    case "allow-always":
    case "reject-once":
    case "reject-always":
      break;
    default:
      return unsupportedDecision(decision);
  }
  const tone: PermissionReceiptTone = isAllowPermissionDecision(decision) ? "allowed" : "rejected";
  const lead = decisionLead(decision, actor, agent, locale);
  const scope = decisionScope(permission, decision, locale);
  const reach = reachQuestion(permission);
  if (reach) {
    return {
      tone,
      ...reachReceipt(permission, reach, place, decision, lead, scope, paired, locale),
    };
  }
  if (paired)
    return {
      tone,
      prefix: lead,
      join: "",
      subject: null,
      suffix:
        scope ??
        (isAllowPermissionDecision(decision) ? m.transcript_status_once({}, { locale }) : ""),
    };
  const terminal = terminalPermissionDescriptor(permission);
  if (terminal?.kind === "exec" && terminal.subject) {
    return { tone, ...execReceipt(terminal.subject, decision, lead, scope, locale) };
  }
  if (terminal?.kind === "open") {
    return { tone, ...openReceipt(terminal.subject, decision, lead, scope, locale) };
  }
  return { tone, ...genericReceipt(permission, decision, lead, scope, locale) };
}

type ReceiptSentence = Omit<PermissionReceiptCopy, "tone">;

/** Allowed: `<lead> <cmd> once` — a bare "Allowed" keeps the board's shape without a separator. */
function allowedPrefix(lead: string, locale: Locale): string {
  return lead === m.transcript_status_allowed({}, { locale })
    ? m.transcript_status_allowed_2({}, { locale })
    : `${lead} · `;
}

function reachPhrase(
  reach: ReachQuestion,
  place: string | null | undefined,
  locale: Locale
): string {
  return m.transcript_status_work_in({ place: place || reach.place.label }, { locale });
}

/** What the agent wanted to do in the place: its exact command, or the tool. */
function reachSubject(permission: PermissionRequest, { action }: ReachQuestion): string {
  return (
    terminalPermissionDescriptor(permission)?.subject ??
    primaryPermissionSubject(action) ??
    action.toolName
  );
}

function reachReceipt(
  permission: PermissionRequest,
  reach: ReachQuestion,
  place: string | null | undefined,
  decision: PermissionDecision,
  lead: string,
  scope: string | null,
  paired: boolean,
  locale: Locale
): ReceiptSentence {
  const phrase = reachPhrase(reach, place, locale);
  const prefix = isAllowPermissionDecision(decision)
    ? `${allowedPrefix(lead, locale)}${phrase}${scope ?? m.transcript_status_once({}, { locale })}`
    : `${lead} · ${phrase}${scope ?? ""}`;
  return {
    prefix,
    join: paired ? "" : " — ",
    subject: paired ? null : reachSubject(permission, reach),
    suffix: "",
  };
}

function execReceipt(
  command: string,
  decision: PermissionDecision,
  lead: string,
  scope: string | null,
  locale: Locale
): ReceiptSentence {
  if (isAllowPermissionDecision(decision)) {
    return {
      prefix: allowedPrefix(lead, locale),
      join: "",
      subject: command,
      suffix: scope ?? m.transcript_status_once({}, { locale }),
    };
  }
  return {
    prefix: `${lead} · `,
    join: "",
    subject: command,
    suffix: scope ?? m.transcript_status_did_not_run({}, { locale }),
  };
}

function openReceipt(
  title: string | null,
  decision: PermissionDecision,
  lead: string,
  scope: string | null,
  locale: Locale
): ReceiptSentence {
  if (isAllowPermissionDecision(decision)) {
    return {
      prefix: `${allowedPrefix(lead, locale)}${m.transcript_status_opening({}, { locale })}`,
      join: "",
      subject: title,
      suffix: scope ?? m.transcript_status_once({}, { locale }),
    };
  }
  return {
    prefix: `${lead} · `,
    join: "",
    subject: title,
    suffix:
      scope ??
      (title
        ? m.transcript_status_did_not_open({}, { locale })
        : m.transcript_status_the_terminal_did_not_open({}, { locale })),
  };
}

function normalizePermissionLabel(value: string): string {
  return value
    .trim()
    .replace(/^MCP Tool\s+/i, "")
    .toLowerCase();
}

function dedupPermissionSubject(toolName: string, subject: string | null): string | null {
  if (!subject) return null;
  return normalizePermissionLabel(subject) === normalizePermissionLabel(toolName) ? null : subject;
}

function genericReceipt(
  permission: PermissionRequest,
  decision: PermissionDecision,
  lead: string,
  scope: string | null,
  locale: Locale
): ReceiptSentence {
  const subject = dedupPermissionSubject(permission.toolName, primaryPermissionSubject(permission));
  const join = subject ? " — " : "";
  if (isAllowPermissionDecision(decision)) {
    return {
      prefix: `${allowedPrefix(lead, locale)}${permission.toolName}${scope ?? m.transcript_status_once({}, { locale })}`,
      join,
      subject,
      suffix: "",
    };
  }
  return {
    prefix: `${lead} · ${permission.toolName}${scope ?? ""}`,
    join,
    subject,
    suffix: "",
  };
}

export function terminalWaitingLead(
  permission: PermissionRequest
): { verb: "run" | "open"; command: string | null } | null {
  const descriptor = terminalPermissionDescriptor(permission);
  return descriptor ? { verb: descriptor.verb, command: descriptor.subject } : null;
}

export interface PermissionExpiredReceiptCopy {
  /** Sentence before the mono subject; carries the "Not decided" lead. */
  prefix: string;
  subject: string | null;
  suffix: string;
}

/**
 * Why a permission ask settled without a decision: `restart` only when the daemon
 * recorded one as the resolution; any other canceled row is a plain cancellation whose
 * cause the daemon did not name.
 */
export type PermissionExpiredCause = "restart" | "canceled" | "expired";

const EXPIRED_LEAD = (locale: Locale): Record<PermissionExpiredCause, string> => ({
  get expired() {
    return m.transcript_status_not_decided_the_request_expired_before_you_answered({}, { locale });
  },
  get restart() {
    return m.transcript_status_not_decided_compozy_os_restarted_before_you_answered({}, { locale });
  },
  get canceled() {
    return m.transcript_status_not_decided_the_request_was_canceled_before_you({}, { locale });
  },
});

/**
 * Copy for a permission ask nobody answered. Names the restart only when the daemon's
 * resolution is evidence of one; otherwise says "canceled" without inventing an actor.
 * Never blames a person or the provider, and keeps the board's "did not run / did not
 * open" tail so the consequence stays explicit.
 */
export function permissionExpiredReceiptCopy(
  permission: PermissionRequest,
  cause: PermissionExpiredCause,
  locale: Locale,
  paired = false,
  place?: string | null
): PermissionExpiredReceiptCopy {
  const lead = EXPIRED_LEAD(locale)[cause];
  const reach = reachQuestion(permission);
  if (reach) {
    const prefix = `${lead} · ${reachPhrase(reach, place, locale)}`;
    return paired
      ? { prefix, subject: null, suffix: "" }
      : { prefix: `${prefix} — `, subject: reachSubject(permission, reach), suffix: "" };
  }
  if (paired) return { prefix: lead, subject: null, suffix: "" };
  const terminal = terminalPermissionDescriptor(permission);
  if (terminal?.kind === "exec" && terminal.subject) {
    return {
      prefix: `${lead} — `,
      subject: terminal.subject,
      suffix: m.transcript_status_did_not_run({}, { locale }),
    };
  }
  if (terminal?.kind === "open") {
    return {
      prefix: `${lead} — `,
      subject: terminal.subject,
      suffix: terminal.subject
        ? m.transcript_status_did_not_open({}, { locale })
        : m.transcript_status_the_terminal_did_not_open({}, { locale }),
    };
  }
  const subject = dedupPermissionSubject(permission.toolName, primaryPermissionSubject(permission));
  return {
    prefix: `${lead} · ${permission.toolName}${subject ? " — " : ""}`,
    subject,
    suffix: "",
  };
}
