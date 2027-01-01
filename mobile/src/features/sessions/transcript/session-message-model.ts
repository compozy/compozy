import type { Locale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/mobile_transcript";

import type { TranscriptMessage } from "@/data/sessions";

import type { Message } from "./messages";
import type { DividerRow, SessionMessageRow, TranscriptRow } from "./transcript-rows";
import { asRecord, isRecord, textOf, type UnknownRecord } from "./values";

export const SESSION_MESSAGE_PART = "data-compozy-session-message";

/** The typed facts of a message. Some of them arrive inside `custom`. */
export function messageMetadata(message: TranscriptMessage): UnknownRecord {
  const metadata = asRecord(message.metadata);
  return isRecord(metadata.custom) ? metadata.custom : metadata;
}

const MONITOR_OUTCOME: Readonly<Record<string, Message>> = {
  exit: m.mobile_transcript_monitor_exit,
  match: m.mobile_transcript_monitor_match,
  timeout: m.mobile_transcript_monitor_timeout,
  stalled: m.mobile_transcript_monitor_stalled,
  timer_elapsed: m.mobile_transcript_monitor_timer,
  daemon_restarted: m.mobile_transcript_monitor_daemon_restarted,
  terminal_unavailable: m.mobile_transcript_monitor_terminal_unavailable,
  pull_request_changed: m.mobile_transcript_monitor_pr_changed,
  pull_request_merged: m.mobile_transcript_monitor_pr_merged,
  pull_request_closed: m.mobile_transcript_monitor_pr_closed,
  forge_unavailable: m.mobile_transcript_monitor_pr_unavailable,
  fire_cap_reached: m.mobile_transcript_monitor_wake_limit,
  condition_met: m.mobile_transcript_monitor_sessions_settled,
};
const CHILD_OUTCOME: Readonly<Record<string, Message>> = {
  needs_attention: m.mobile_transcript_child_needs_attention,
  stopped: m.mobile_transcript_child_stopped,
  failed: m.mobile_transcript_child_failed,
  completed: m.mobile_transcript_child_completed,
};
const CHILD_KINDS = new Set(["", "session_child", "session_child_settled"]);

function divider(key: string, icon: DividerRow["icon"], text: string): DividerRow {
  return { kind: "divider", key, icon, tone: "default", text, detail: null, busy: false };
}

/**
 * A message that CompozyOS wrote to wake the agent. The user did not send it, so only the wakes
 * that say something to the user have a row. A mark holds the reply of another session.
 */
export function wakeRow(
  synthetic: UnknownRecord,
  key: string,
  locale: Locale
): TranscriptRow | null {
  const kind = textOf(synthetic.kind) ?? "";
  const reason = textOf(synthetic.reason) ?? "";
  const agentName = textOf(synthetic.child_agent_name);
  const childId = textOf(synthetic.child_session_id);
  if (kind === "monitor") {
    const message =
      MONITOR_OUTCOME[reason.replace(/^monitor_/u, "")] ?? m.mobile_transcript_monitor_other;
    const outcome = message({}, { locale });
    const summary = textOf(synthetic.summary);
    const text = summary
      ? m.mobile_transcript_monitor_fired_summary({ summary, outcome }, { locale })
      : m.mobile_transcript_monitor_fired({ outcome }, { locale });
    return divider(key, "monitor", text);
  }
  if (kind === "subagent_wake" && reason === "subagent_settled") {
    return divider(key, "agent", m.mobile_transcript_subagent_update({}, { locale }));
  }
  if (kind === "session_child" && reason === "children_coalesced") {
    return divider(key, "agent", m.mobile_transcript_child_session_updates({}, { locale }));
  }
  const message =
    kind === "session_ended_early"
      ? m.mobile_transcript_child_stopped_early
      : CHILD_KINDS.has(kind)
        ? CHILD_OUTCOME[reason]
        : undefined;
  if (!childId || !message) return null;
  const outcome = message({}, { locale });
  const text = agentName
    ? m.mobile_transcript_child_session_name({ name: agentName, outcome }, { locale })
    : m.mobile_transcript_child_session({ outcome }, { locale });
  return divider(key, "agent", text);
}

/** The card of a message that another session or an automation sent. Null for the user's own. */
export function receivedRow(
  metadata: UnknownRecord,
  key: string,
  { text, steer, locale }: { text: string; steer: string | null; locale: Locale }
): SessionMessageRow | null {
  const origin = asRecord(metadata.origin);
  const base = {
    kind: "session-message",
    key,
    text,
    earlier: [],
  } as const;
  if (origin.kind === "session" && textOf(origin.session_id)) {
    const agentName = textOf(origin.agent_name);
    const name = textOf(origin.title_at_send) ?? agentName;
    const facts = steer ? [steer] : [];
    if (origin.notify_on_complete === true) {
      facts.push(m.mobile_transcript_fact_reply_requested({}, { locale }));
    }
    if (textOf(origin.in_reply_to)) {
      facts.push(m.mobile_transcript_fact_in_reply({}, { locale }));
    }
    return {
      ...base,
      direction: "received",
      title: name
        ? m.mobile_transcript_from_name({ name }, { locale })
        : m.mobile_transcript_from_session({}, { locale }),
      agentName,
      facts,
      // Two computers can hold the same session ID.
      sender: `session:${textOf(origin.computer_id) ?? textOf(origin.computer_name) ?? ""}:${String(origin.session_id)}`,
    };
  }
  if (origin.kind === "extension") {
    const host = textOf(origin.provenance)?.replace(/^extension:/u, "") ?? "";
    const named = host && !host.startsWith("sha256:");
    const source = host === "swarm" ? "Swarm" : named ? host : null;
    return {
      ...base,
      direction: "automated",
      title: m.mobile_transcript_automated_message({}, { locale }),
      agentName: null,
      facts: [source ?? m.mobile_transcript_extension({}, { locale })],
      sender: `extension:${source ?? ""}`,
    };
  }
  return null;
}

/** The card that sent a message for the user, for "via Refund review". */
export function componentOf(metadata: UnknownRecord): string | null {
  const origin = asRecord(metadata.origin);
  if (origin.kind !== "component") return null;
  return (
    textOf(origin.title_at_send) ?? textOf(origin.provenance)?.replace(/^component:/u, "") ?? null
  );
}

/** Messages in a row from one sender join into one card that shows the newest one. */
export function joinSenders(rows: readonly TranscriptRow[]): TranscriptRow[] {
  const joined: TranscriptRow[] = [];
  for (const row of rows) {
    const last = joined.at(-1);
    if (
      row.kind === "session-message" &&
      last?.kind === "session-message" &&
      last.sender === row.sender
    ) {
      joined[joined.length - 1] = {
        ...row,
        // The group keeps the key of its first message, so an open card stays open.
        key: last.key,
        earlier: [...last.earlier, last.text],
      };
    } else {
      joined.push(row);
    }
  }
  return joined;
}
