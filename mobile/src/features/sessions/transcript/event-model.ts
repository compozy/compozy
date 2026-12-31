import {
  clarifyAnsweredItems,
  deliveryCheckAlert,
  isAgentEventPayload,
  isClarifyEventData,
  isCompactionItemData,
  isDeliveryCheckPayload,
  parseClarifyEvent,
  parseProviderFailure,
  type AgentEventPayload,
  type DeliveryCheckAlert,
} from "@compozy/client-core";
import type { Locale } from "@compozy/i18n";
import { mobile_composer_worktree_missing } from "@compozy/i18n/messages/mobile_composer";
import * as m from "@compozy/i18n/messages/mobile_transcript";
import * as transcript from "@compozy/i18n/messages/transcript";

import { missingWorktreeError, providerNeedsLogin } from "@/data/api-error";
import type { TranscriptMessagePart } from "@/data/sessions";

import { countText, type CountMessages, type Message } from "./messages";
import type { SteerNote, SteerStatus, TranscriptRow } from "./transcript-rows";
import { asRecord, firstText, instantOf, isRecord, textOf } from "./values";

/** Where a row is read: on which computer, and in which language. */
export interface Place {
  computerName: string;
  locale: Locale;
}

type Marker = NonNullable<AgentEventPayload["marker"]>;

const MARKER = "transcript_marker.";
const MARKER_EVENTS = new Set(["transcript_marker.created", "transcript_marker.redacted"]);
/** Acknowledgements of a prompt. The place of the message already shows them. */
const SILENT_MARKER = /prompt_(?:accepted|queued|steered|interrupted|dropped|cancel)/u;
const STOP_MARKERS = new Set([`${MARKER}prompt_cancel`, `${MARKER}prompt_interrupted`]);
const USER_STOP_REASONS = [
  "cancelled",
  "canceled",
  "interrupted",
  "aborted",
  "stopped",
  "user_canceled",
];
/** Stops that a person or a limit caused. They are not failures of the session. */
const CALM_STOP_REASONS = new Set([...USER_STOP_REASONS, "timeout", "owner_released", "shutdown"]);
const FAILED_STOP_REASONS = new Set(["error", "agent_crashed"]);

/** The event of a part, or null when the part carries none. */
export function eventOf(part: TranscriptMessagePart): AgentEventPayload | null {
  return part.type === "data-compozy-event" && isAgentEventPayload(part.data) ? part.data : null;
}

function markerOf(event: AgentEventPayload): Marker | null {
  if (event.marker) return event.marker;
  if (!MARKER_EVENTS.has(event.type)) return null;
  const raw = asRecord(event.raw);
  const kind = textOf(raw.kind) ?? textOf(event.title);
  const summary = textOf(raw.summary) ?? textOf(event.text);
  const occurredAt = textOf(raw.occurred_at) ?? textOf(event.timestamp);
  if (!kind || !summary || !occurredAt) return null;
  return { kind, summary, occurred_at: occurredAt, evidence: asRecord(raw.evidence) } as Marker;
}

export interface Steer extends SteerNote {
  /** The message that the marker speaks about. */
  messageId: string | null;
  /** The message replaced the turn that was in progress. */
  replacedTurn: boolean;
}

const STEER_DELIVERY: Readonly<Record<string, SteerStatus>> = {
  pending_boundary: "waits-for-tool",
  after_turn: "waits-for-turn",
  injected: "delivered",
  pending_injection: "after-tool",
  interrupt_fallback: "replaced-turn",
};
const STEER_TEXT: Record<SteerStatus, Message> = {
  "waits-for-tool": m.mobile_transcript_steer_waits_for_tool,
  "waits-for-turn": m.mobile_transcript_steer_waits_for_turn,
  delivered: m.mobile_transcript_steer_delivered,
  "after-tool": m.mobile_transcript_steer_after_tool,
  "replaced-turn": m.mobile_transcript_steer_replaced_turn,
  superseded: m.mobile_transcript_steer_superseded,
  "from-queue": m.mobile_transcript_from_queue,
};

/** The line below a message that reached a turn in progress. */
export function steerText({ status, position }: SteerNote, locale: Locale): string {
  return status === "from-queue" && position
    ? m.mobile_transcript_from_queue_position({ position }, { locale })
    : STEER_TEXT[status]({}, { locale });
}

/** How a message of the user reached a turn, from the record that the computer keeps. */
export function steerOf(event: AgentEventPayload): Steer | null {
  const marker = markerOf(event);
  if (!marker) return null;
  const evidence = asRecord(marker.evidence);
  const messageId = textOf(evidence.message_id) ?? textOf(event.message_id);
  const note = { messageId, position: null, superseded: false, replacedTurn: false };
  switch (marker.kind) {
    case `${MARKER}prompt_steered`: {
      const status = STEER_DELIVERY[String(evidence.steer_delivery)] ?? "delivered";
      const replacedTurn = status === "replaced-turn";
      return { ...note, status, kind: replacedTurn ? "interrupt" : "steer", replacedTurn };
    }
    case `${MARKER}prompt_superseded`:
      return { ...note, status: "superseded", kind: "steer", superseded: true };
    case `${MARKER}prompt_accepted`: {
      const place = evidence.queue_position;
      const position = place == null || place === "" ? null : String(place);
      return { ...note, status: "from-queue", position, kind: "queue" };
    }
    default:
      return null;
  }
}

const RECEIPT_KINDS: Partial<Record<string, TurnOutcome["kind"]>> = {
  user_requested: "stopped",
  quota_wait: "quota-wait",
};

export interface TurnOutcome {
  turnId: string;
  /**
   * "stopped" is a stop of the user, and "session-stopped" is one that the user did not ask for.
   * CompozyOS stops a turn with "quota-wait" to wait for quota.
   */
  kind: "stopped" | "session-stopped" | "quota-wait" | "failed";
  endedAt: number | null;
  /** The computer confirmed that the turn stopped. */
  verified: boolean;
}

/** How the turn of an event ended, or null when the event does not end one. */
export function turnOutcomeOf(event: AgentEventPayload): TurnOutcome | null {
  const endedAt = instantOf(event.timestamp);
  if (event.type === "session.turn_quiesced") {
    const raw = asRecord(event.raw);
    const turnId = textOf(raw.turn_id) ?? textOf(event.turn_id);
    if (raw.scope !== "turn" || !turnId) return null;
    const kind = RECEIPT_KINDS[textOf(raw.stop_cause) ?? "user_requested"] ?? "session-stopped";
    return { turnId, kind, endedAt, verified: raw.verified === true };
  }
  const turnId = textOf(event.turn_id) ?? "";
  if (event.type === "session_stopped") {
    // A session that stops between turns ends no turn.
    if (!turnId) return null;
    const reason = event.stop_reason?.toLowerCase() ?? "";
    if (FAILED_STOP_REASONS.has(reason)) {
      return { turnId, kind: "failed", endedAt, verified: false };
    }
    const byUser = USER_STOP_REASONS.includes(reason);
    return { turnId, kind: byUser ? "stopped" : "session-stopped", endedAt, verified: false };
  }
  return STOP_MARKERS.has(markerOf(event)?.kind ?? "")
    ? { turnId, kind: "stopped", endedAt, verified: false }
    : null;
}

function isSessionError(event: AgentEventPayload): boolean {
  if (event.type !== "error") return false;
  if (event.provider_error || textOf(event.failure?.summary)) {
    return event.failure?.kind !== "cancellation" || Boolean(event.provider_error);
  }
  const reason = event.stop_reason?.trim().toLowerCase() ?? "";
  return event.failure?.kind !== "cancellation" && !CALM_STOP_REASONS.has(reason);
}

function errorText(event: AgentEventPayload, { computerName, locale }: Place): string {
  const error =
    parseProviderFailure(event.failure?.summary).detail ??
    parseProviderFailure(event.error).detail ??
    textOf(event.text) ??
    m.mobile_transcript_turn_not_completed({}, { locale });
  if (missingWorktreeError(error)) return mobile_composer_worktree_missing({}, { locale });
  // The provider account is on the computer, so the phone cannot sign in to it (US-016.EC-2).
  return providerNeedsLogin(event.provider_error?.code)
    ? `${error}\n${m.mobile_transcript_sign_in_on({ computer: computerName }, { locale })}`
    : error;
}

type Notice = Extract<TranscriptRow, { kind: "notice" }>;
type NoticeTone = Notice["tone"];

function markerTone(kind: string): NoticeTone {
  if (/failure|move_failed/u.test(kind)) return "error";
  return /recovered|runtime_changed|session_move/u.test(kind) ? "info" : "warning";
}

function reloadText(event: AgentEventPayload, locale: Locale): string | null {
  const raw = asRecord(event.raw);
  const names = (value: unknown) =>
    Array.isArray(value) ? value.filter(item => typeof item === "string").join(", ") : "";
  const added = names(raw.added);
  const removed = names(raw.removed);
  switch (raw.outcome) {
    case "failed": {
      const runtime = textOf(raw.runtime) ?? m.mobile_transcript_the_coding_agent({}, { locale });
      return m.mobile_transcript_mcp_start_failed({ runtime }, { locale });
    }
    case "replayed":
      return m.mobile_transcript_mcp_replayed({}, { locale });
    case "applied":
      if (added && removed) {
        return m.mobile_transcript_mcp_added_removed({ added, removed }, { locale });
      }
      if (added) return m.mobile_transcript_mcp_added({ added }, { locale });
      if (removed) return m.mobile_transcript_mcp_removed({ removed }, { locale });
      return m.mobile_transcript_mcp_changed({}, { locale });
    default:
      return null;
  }
}

function answerRow(event: AgentEventPayload, key: string): TranscriptRow | null {
  const view = parseClarifyEvent(event);
  // An open question has its own card below the transcript.
  if (!view || view.status === "pending") return null;
  return { kind: "answer", key, items: clarifyAnsweredItems(view) };
}

function queueFailureLabel(code: unknown, locale: Locale): string {
  switch (code) {
    case "provider_unavailable":
      return transcript.transcript_queue_failure_provider({}, { locale });
    case "timeout":
      return transcript.transcript_queue_failure_timeout({}, { locale });
    case "canceled":
      return transcript.transcript_queue_failure_canceled({}, { locale });
    case "invalid_input":
      return transcript.transcript_queue_failure_input({}, { locale });
    default:
      return transcript.transcript_queue_failure_dispatch({}, { locale });
  }
}

function markerRow(marker: Marker, key: string, locale: Locale): TranscriptRow | null {
  const text = marker.summary.trim();
  const moved = /^Session moved · (.+?) → (.+)$/u.exec(text);
  if (marker.kind === `${MARKER}session_moved` && moved) {
    const [, from = "", to = ""] = moved;
    const line = { kind: "divider", key, icon: "move", tone: "default" } as const;
    const words = m.mobile_transcript_session_moved({ from, to }, { locale });
    return { ...line, text: words, detail: null, busy: false };
  }
  const evidence = asRecord(marker.evidence);
  if (
    marker.kind === `${MARKER}prompt_dropped` &&
    evidence.queue_status === "failed" &&
    typeof evidence.failure_code === "string"
  ) {
    const reason = queueFailureLabel(evidence.failure_code, locale);
    const message = textOf(evidence.authored_text);
    return notice(key, "warning", message ? `${reason} ${message}` : reason, marker.kind);
  }
  if (
    marker.kind === `${MARKER}prompt_dropped` &&
    evidence.queue_status === "canceled" &&
    evidence.mode === "queue"
  ) {
    const removed = m.mobile_transcript_queued_removed({}, { locale });
    return notice(key, "info", removed, marker.kind);
  }
  if (marker.kind === `${MARKER}tools_unavailable`) {
    const unavailable = m.mobile_transcript_tools_unavailable({}, { locale });
    return notice(key, "warning", unavailable, marker.kind);
  }
  if (SILENT_MARKER.test(marker.kind) || !text) return null;
  return notice(key, markerTone(marker.kind), text, marker.kind);
}

function notice(key: string, tone: NoticeTone, text: string, event: string): Notice {
  return { kind: "notice", key, tone, text, count: 1, event: `${event}:${text}` };
}

/** The row of an event. Null when the transcript shows the event in another way, or not at all. */
export function eventRow(
  event: AgentEventPayload,
  key: string,
  place: Place,
  /** The steer already shows below the message that it speaks about. */
  steerShown: (steer: Steer) => boolean
): TranscriptRow | null {
  if (isClarifyEventData(event)) return answerRow(event, key);
  if (event.type === "session.mcp_reloaded") {
    const text = reloadText(event, place.locale);
    const failed = asRecord(event.raw).outcome === "failed";
    return text ? notice(key, failed ? "warning" : "info", text, event.type) : null;
  }
  if (isSessionError(event)) {
    return notice(key, "error", errorText(event, place), "error");
  }
  if (event.type === "runtime_warning") {
    const text = textOf(event.text) ?? textOf(event.title);
    return text ? notice(key, "warning", text, event.type) : null;
  }
  const steer = steerOf(event);
  if (steer) {
    return steerShown(steer) ? null : notice(key, "info", steerText(steer, place.locale), "steer");
  }
  const marker = markerOf(event);
  return marker ? markerRow(marker, key, place.locale) : null;
}

/** The line of a compaction. It changes in place while the computer works on it. */
export function compactionRow(data: unknown, key: string, locale: Locale): TranscriptRow | null {
  if (!isCompactionItemData(data)) return null;
  const line = { kind: "divider", key, icon: "compaction", busy: false } as const;
  switch (data.status) {
    case "in_progress": {
      const text = m.mobile_transcript_compacting({}, { locale });
      return { ...line, tone: "default", text, detail: null, busy: true };
    }
    case "failed": {
      const detail = textOf(data.error);
      const error = missingWorktreeError(detail)
        ? mobile_composer_worktree_missing({}, { locale })
        : detail;
      const text = error
        ? m.mobile_transcript_compaction_failed_reason({ error }, { locale })
        : m.mobile_transcript_compaction_failed({}, { locale });
      return { ...line, tone: "error", text, detail: null };
    }
    case "cancelled": {
      const text = m.mobile_transcript_compaction_canceled({}, { locale });
      return { ...line, tone: "default", text, detail: null };
    }
    default: {
      const text = m.mobile_transcript_compacted({}, { locale });
      return { ...line, tone: "default", text, detail: textOf(data.summary) };
    }
  }
}

const PROPOSALS: CountMessages = {
  one: m.mobile_transcript_proposals_one,
  other: m.mobile_transcript_proposals_other,
};

const DELIVERY_ALERTS: Record<DeliveryCheckAlert, { title: Message; text: Message }> = {
  needs_you: {
    title: m.mobile_transcript_delivery_needs_you_title,
    text: m.mobile_transcript_delivery_needs_you_body,
  },
  blocked: {
    title: m.mobile_transcript_delivery_blocked_title,
    text: m.mobile_transcript_delivery_blocked_body,
  },
};

/** The check of a finished turn. Null when the turn asks nothing of the user. */
function deliveryRow(payload: unknown, key: string, locale: Locale): TranscriptRow | null {
  const alert = deliveryCheckAlert(payload);
  if (!alert) return null;
  const { title, text } = DELIVERY_ALERTS[alert];
  return {
    kind: "report",
    key,
    title: title({}, { locale }),
    text: text({}, { locale }),
    proposals: [],
  };
}

/** The report of an always-on agent. The phone shows it, and the computer keeps its choices. */
export function reportRow(data: unknown, key: string, locale: Locale): TranscriptRow | null {
  if (!isRecord(data) || typeof data.report_id !== "string") return null;
  const payload = asRecord(data.payload);
  if (isDeliveryCheckPayload(payload)) return deliveryRow(payload, key, locale);
  const summary = asRecord(payload.summary);
  const proposals = (Array.isArray(payload.proposals) ? payload.proposals : [])
    .filter(isRecord)
    .flatMap(item => {
      const title = textOf(item.title);
      return title ? [{ title, text: textOf(item.body) ?? "" }] : [];
    });
  const text = textOf(summary.body) ?? firstText(payload, "detail", "reason") ?? "";
  const title =
    textOf(summary.title) ??
    (proposals.length > 0
      ? countText(PROPOSALS, proposals.length, locale)
      : m.mobile_transcript_report({}, { locale }));
  return text || proposals.length > 0 ? { kind: "report", key, title, text, proposals } : null;
}
