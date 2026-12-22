import {
  isAgentEventPayload,
  normalizePermissionDecision,
  permissionCancellationStatus,
  primaryPermissionSubject,
  toPermissionRequest,
  type CompozyPermissionData,
  type PermissionRequest,
} from "@compozy/client-core";
import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/mobile_transcript";

import { commandLine } from "@/features/needs-you/terminal-request";

import type { Message } from "./messages";
import type { ReceiptRow } from "./transcript-rows";

/** A permission request with the decision that settled it. */
export interface PermissionReceipt {
  /** The call that the request belongs to. */
  toolCallId: string | null;
  /** A rule or the permission level answered, and nobody saw a question. */
  automatic: boolean;
  allowed: boolean;
  /** The sentence without the subject, for the line of the call itself. */
  short: string;
  row: Omit<ReceiptRow, "key">;
}

/** What a decision says: about one request, or about each later one in this project. */
interface DecisionMessages {
  once: Message;
  always: Message;
}

const ALLOWED: DecisionMessages = {
  once: m.mobile_transcript_allowed_once,
  always: m.mobile_transcript_allowed_always,
};
const REFUSED: DecisionMessages = {
  once: m.mobile_transcript_refused_once,
  always: m.mobile_transcript_refused_always,
};
const ALLOWED_BY_RUNTIME: DecisionMessages = {
  once: m.mobile_transcript_allowed_runtime_once,
  always: m.mobile_transcript_allowed_runtime_always,
};
const ALLOWED_BY: Readonly<Record<string, DecisionMessages>> = {
  agent: {
    once: m.mobile_transcript_allowed_agent_once,
    always: m.mobile_transcript_allowed_agent_always,
  },
  rule: {
    once: m.mobile_transcript_allowed_rule_once,
    always: m.mobile_transcript_allowed_rule_always,
  },
  policy: {
    once: m.mobile_transcript_allowed_policy_once,
    always: m.mobile_transcript_allowed_policy_always,
  },
  provider: ALLOWED_BY_RUNTIME,
  system: ALLOWED_BY_RUNTIME,
};
const REFUSED_BY_RUNTIME: DecisionMessages = {
  once: m.mobile_transcript_refused_runtime_once,
  always: m.mobile_transcript_refused_runtime_always,
};
const REFUSED_BY: Readonly<Record<string, DecisionMessages>> = {
  operator: {
    once: m.mobile_transcript_refused_operator_once,
    always: m.mobile_transcript_refused_operator_always,
  },
  agent: {
    once: m.mobile_transcript_refused_agent_once,
    always: m.mobile_transcript_refused_agent_always,
  },
  rule: {
    once: m.mobile_transcript_refused_rule_once,
    always: m.mobile_transcript_refused_rule_always,
  },
  policy: {
    once: m.mobile_transcript_refused_policy_once,
    always: m.mobile_transcript_refused_policy_always,
  },
  provider: REFUSED_BY_RUNTIME,
  system: REFUSED_BY_RUNTIME,
  timeout: {
    once: m.mobile_transcript_refused_timeout,
    always: m.mobile_transcript_refused_timeout,
  },
  repeat_denied: {
    once: m.mobile_transcript_refused_repeat,
    always: m.mobile_transcript_refused_repeat,
  },
};

function isPermission(data: unknown): data is CompozyPermissionData {
  return isAgentEventPayload(data) && typeof data.request_id === "string";
}

/** The command with all its arguments, or the file. Null for a command that has no exact line. */
function receiptSubject(request: PermissionRequest): string | null {
  const { command, args } = request.toolInput;
  if (typeof command === "string" && command.trim() !== "") return commandLine(command, args);
  return primaryPermissionSubject(request);
}

/** Reads a settled request. An open one has its own card below the transcript. */
export function permissionReceipt(data: unknown, locale: Locale): PermissionReceipt | null {
  if (!isPermission(data)) return null;
  const actor = data.resolved_by ?? "";
  const request = toPermissionRequest(data);
  const subject = receiptSubject(request);
  const common = {
    toolCallId: data.provider_tool_call_id?.trim() || data.tool_call_id?.trim() || null,
    automatic: actor === "policy" || actor === "rule",
  };
  const canceled = permissionCancellationStatus(data);
  if (canceled) {
    const lead =
      canceled === "timed_out"
        ? m.mobile_transcript_undecided_expired({}, { locale })
        : m.mobile_transcript_undecided_canceled({}, { locale });
    const row = { kind: "receipt", allowed: false, text: lead, subject } as const;
    return { ...common, allowed: false, short: lead, row };
  }
  const decision = normalizePermissionDecision(data.decision);
  if (!decision) return null;
  const allowed = decision === "allow-once" || decision === "allow-always";
  const always = decision === "allow-always" || decision === "reject-always";
  const messages = allowed ? (ALLOWED_BY[actor] ?? ALLOWED) : (REFUSED_BY[actor] ?? REFUSED);
  // Without a command or a file, the request is named by its tool.
  const named = subject ? "" : ` · ${request.toolName}`;
  const short = messages[always ? "always" : "once"]({}, { locale });
  return {
    ...common,
    allowed,
    short,
    row: { kind: "receipt", allowed, text: `${short}${named}`, subject },
  };
}
