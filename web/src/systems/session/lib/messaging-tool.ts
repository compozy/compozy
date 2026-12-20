import { type Locale, getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/session_status";
import type { UIMessage } from "../types";
import { SESSION_PROMPT_TOOL_NAME, sessionPromptMessageText } from "./session-message-payload";
import { asRecord, readNonEmptyString } from "./session-terminal-tools";
import { compactSessionSummary } from "./session-summary";
import { resolveRegisteredToolName } from "./tool-labels";

export interface MessagingToolSummary {
  verb?: string;
  subject: string;
  state?: string;
  detail?: string;
  failure?: string;
}

const DELEGATE = "compozy__subagent_delegate";
const STATUS = "compozy__subagent_status";
const CANCEL = "compozy__subagent_cancel";

function objectOutput(value: unknown): Record<string, unknown> {
  if (typeof value !== "string") return asRecord(value);
  if (!value.trimStart().startsWith("{")) return {};
  try {
    return asRecord(JSON.parse(value));
  } catch {
    return {};
  }
}

// The provider may send an MCP envelope, a direct DTO or a serialized result.
// Decode only known output channels, never a title or prose in the transcript.
function messagingOutput(result: UIMessage["toolResult"]): Record<string, unknown> {
  const raw = objectOutput(result?.rawOutput);
  for (const source of [
    raw.structuredContent,
    raw.structured,
    raw.raw_output,
    raw.rawOutput,
    raw,
    result?.stdout,
    result?.content,
  ]) {
    const record = objectOutput(source);
    if (record.prompt || record.status || record.subagent_id || record.error) return record;
  }
  return {};
}

function promptState(
  prompt: Record<string, unknown>,
  locale: Locale = getLocale()
): string | undefined {
  if (prompt.delivery === "held")
    return prompt.held_reason === "instance_archived"
      ? m.session_status_held_agent_archived({}, { locale })
      : m.session_status_held_until_it_resumes({}, { locale });
  if (prompt.disposition === "later") return m.session_status_in_later({}, { locale });
  if (prompt.steer_delivery === "injected") return m.session_status_steered({}, { locale });
  if (prompt.steer_delivery === "pending_injection" || prompt.steer_delivery === "pending_boundary")
    return m.session_status_waiting_for_the_current_tool({}, { locale });
  if (prompt.delivery === "after_turn" || prompt.steer_delivery === "after_turn")
    return m.session_status_after_this_turn({}, { locale });
  if (prompt.disposition === "queued" || prompt.status === "queued")
    return m.session_status_queued({}, { locale });
  return undefined;
}

function subagentState(
  output: Record<string, unknown>,
  locale: Locale = getLocale()
): string | undefined {
  if (
    output.child_activity === "working" &&
    ["completed", "failed", "canceled", "interrupted"].includes(String(output.status))
  )
    return m.session_status_working({}, { locale });
  switch (output.status) {
    case "queued":
      return m.session_status_queued({}, { locale });
    case "running":
      return output.work_state === "waiting_for_children"
        ? m.session_status_waiting_on_subagents({}, { locale })
        : m.session_status_working({}, { locale });
    case "waiting":
      return m.session_status_waiting_for_you({}, { locale });
    case "completed":
      return output.child_activity === "idle" &&
        (output.delivery === "delivered" || output.delivery === "acknowledged")
        ? m.session_status_idle({}, { locale })
        : m.session_status_done({}, { locale });
    case "cancel_requested":
      return m.session_status_stopping({}, { locale });
    case "failed":
      return m.session_status_failed({}, { locale });
    case "canceled":
      return m.session_status_canceled({}, { locale });
    case "interrupted":
      return m.session_status_interrupted({}, { locale });
    default:
      return undefined;
  }
}

/** Fallback rows only. The timeline removes calls already owned by a sent or subagent card. */
export function messagingToolSummary(
  message: UIMessage,
  locale: Locale = getLocale()
): MessagingToolSummary | null {
  const name = resolveRegisteredToolName(message.toolName ?? "");
  if (name !== SESSION_PROMPT_TOOL_NAME && name !== DELEGATE && name !== STATUS && name !== CANCEL)
    return null;
  const input = message.toolInput ?? {};
  const args = asRecord(input.arguments ?? input);
  const output = messagingOutput(message.toolResult);
  const failure = readNonEmptyString(asRecord(output.error).message) ?? undefined;
  if (name === SESSION_PROMPT_TOOL_NAME) {
    const prompt = asRecord(output.prompt);
    const state = promptState(prompt, locale);
    const detail = sessionPromptMessageText(input);
    const target =
      readNonEmptyString(prompt.target_session_id) ?? readNonEmptyString(args.session_id);
    const subject = detail || target || "";
    const context = [
      target && detail ? m.session_status_to_target({ target }, { locale }) : null,
      asRecord(prompt.reply_watch).state === "armed"
        ? m.session_status_reply_requested({}, { locale })
        : null,
      prompt.replayed === true ? m.session_status_replayed({}, { locale }) : null,
    ]
      .filter(Boolean)
      .join(" · ");
    return { subject, state, detail: context, failure };
  }
  const title = readNonEmptyString(output.title) ?? readNonEmptyString(args.title);
  const task = readNonEmptyString(args.task);
  const subject = title ?? task ?? readNonEmptyString(args.subagent_id) ?? "";
  const result =
    output.child_activity === "working"
      ? readNonEmptyString(output.progress)
      : (readNonEmptyString(output.error) ??
        readNonEmptyString(output.result) ??
        readNonEmptyString(output.progress));
  const detail = result ?? (title ? task : null);
  const verb =
    name === CANCEL && output.status && output.status !== "canceled"
      ? m.session_status_requested_cancellation({}, { locale })
      : undefined;
  return {
    subject,
    state: subagentState(output, locale),
    detail: detail ?? undefined,
    failure,
    verb,
  };
}

export function messagingPreview(summary: MessagingToolSummary): string {
  return compactSessionSummary([summary.state, summary.subject].filter(Boolean).join(" · "));
}
