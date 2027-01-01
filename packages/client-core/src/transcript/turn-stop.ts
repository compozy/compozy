// The most recent turn in a loaded transcript, and who stopped a turn. Both apps read these facts.

import { isRecord } from "../internal/records";
import { messageHasCompactionPart, messageHasReportPart } from "../messages/message-parts";
import type { SessionTimelinePart } from "./session-timeline-parts";
import { stringField, toTimelineParts } from "./timeline-message-parts";

export interface ThreadStatusMessage {
  id?: string;
  role?: string;
  content?: unknown;
  status?: unknown;
  createdAt?: unknown;
  /** The thread shape keeps the daemon's message metadata under `custom`. */
  metadata?: { custom?: unknown } | undefined;
}

export const INTERRUPT_STOP_REASONS = new Set([
  "cancelled",
  "canceled",
  "interrupted",
  "aborted",
  "stopped",
  "user_canceled",
]);
export const SUPERVISION_STOPPED_EVENT = "session.supervision_stopped";
const SESSION_STOP_ESCALATED_EVENT = "session.stop_escalated";
const TRANSCRIPT_MARKER_EVENT = "transcript_marker.created";
const TERMINAL_MARKER_KINDS = new Set([
  "transcript_marker.prompt_timeout",
  "transcript_marker.prompt_cancel",
  "transcript_marker.prompt_interrupted",
]);
export const SESSION_STOPPED_EVENT = "session_stopped";
/** CompozyOS stops a turn with this cause to wait for quota. A session has it only when that stop failed. */
export const QUOTA_WAIT_CAUSE = "quota_wait";
const FAILED_STOP_REASONS = new Set(["error", "agent_crashed"]);

// A compaction message (the item the agent's own compaction projects) is carried
// as an assistant message but belongs to no turn: it is never the reply, never the
// end of the last turn, and never splits a turn in two, so the scans step over it.
// A report is the same: it lands beside turns and is never one.
export function isCompactionMessage(message: ThreadStatusMessage | undefined): boolean {
  return (
    message !== undefined &&
    (messageHasCompactionPart(message.content) || messageHasReportPart(message.content))
  );
}

export function instantMs(value: unknown): number | null {
  if (value instanceof Date) return value.getTime();
  if (typeof value === "number" && Number.isFinite(value)) return value;
  if (typeof value === "string") {
    const parsed = Date.parse(value);
    return Number.isFinite(parsed) ? parsed : null;
  }
  return null;
}

/** Only a recorded cancellation attributes a session stop to the operator. */
export function sessionStopCause(reason: string | undefined): "user" | "failure" | "other" {
  const normalized = reason?.toLowerCase() ?? "";
  if (FAILED_STOP_REASONS.has(normalized)) return "failure";
  return INTERRUPT_STOP_REASONS.has(normalized) ? "user" : "other";
}

/** Who ended a turn, from the `stop_cause` of its receipt. No cause means the operator. */
export function turnStopCause(cause: string | undefined): "user" | "quota_wait" | "other" {
  if (cause === QUOTA_WAIT_CAUSE) return QUOTA_WAIT_CAUSE;
  return !cause || cause === "user_requested" ? "user" : "other";
}

// The daemon persists the session's end as a group of its own after the
// authored turn: `session.stop_escalated`, `session_stopped`,
// `session.supervision_stopped`, the timeout/cancel marker — and the live tail
// carries a stop it saw as an `error` event with the stop reason. Such a group
// records how the preceding turn ended; it is not a turn of its own.
function isTerminalEvidencePart(part: SessionTimelinePart): boolean {
  if (part.kind !== "data" || part.name !== "data-compozy-event") return false;
  const data = part.data;
  if (!isRecord(data)) return false;
  const type = stringField(data, "type");
  if (type === "error") return stringField(data, "stop_reason") !== undefined;
  if (type === TRANSCRIPT_MARKER_EVENT) {
    const marker = data.marker;
    return isRecord(marker) && TERMINAL_MARKER_KINDS.has(stringField(marker, "kind") ?? "");
  }
  return (
    type === SESSION_STOPPED_EVENT ||
    type === SUPERVISION_STOPPED_EVENT ||
    type === SESSION_STOP_ESCALATED_EVENT
  );
}

// When the operator sent the prompt, as the daemon recorded it on the message
// (`metadata.timestamp`); never a wall clock.
function userSentAtMs(message: ThreadStatusMessage): number | null {
  const custom = message.metadata?.custom;
  return isRecord(custom) ? instantMs(stringField(custom, "timestamp")) : null;
}

// The daemon projects one turn as several assistant messages (its segments,
// single-event receipts) and persists the session's end as a synthetic group of
// its own. The turn is the union of every trailing assistant message after the
// operator's prompt: the authored segments plus a trailing terminal-only group,
// which records how that turn ended. The prompt's own instant bounds the span.
export function lastTurnParts(
  messages: readonly ThreadStatusMessage[],
  lastIndex = messages.length - 1
) {
  while (lastIndex >= 0 && isCompactionMessage(messages[lastIndex])) lastIndex -= 1;
  const last = messages[lastIndex];
  if (!last || last.role !== "assistant") return null;
  const segments: { turnId: string; parts: SessionTimelinePart[] }[] = [];
  let sentAtMs: number | null = null;
  for (let index = lastIndex; index >= 0; index -= 1) {
    const message = messages[index];
    if (isCompactionMessage(message)) continue;
    if (!message || message.role !== "assistant") {
      if (message?.role === "user") sentAtMs = userSentAtMs(message);
      break;
    }
    const parts = toTimelineParts(message);
    const turnId = parts.find(part => part.turnId)?.turnId ?? message.id ?? "";
    const current = segments[0];
    if (current && current.turnId === turnId) current.parts.unshift(...parts);
    else segments.unshift({ turnId, parts: [...parts] });
  }
  let authoredIndex = segments.length - 1;
  while (authoredIndex > 0) {
    const segment = segments[authoredIndex]!;
    if (segment.parts.length === 0 || !segment.parts.every(isTerminalEvidencePart)) break;
    authoredIndex -= 1;
  }
  const authored = segments[authoredIndex]!;
  return {
    message: last,
    parts: segments.slice(authoredIndex).flatMap(segment => segment.parts),
    turnId: authored.turnId,
    sentAtMs,
  };
}

// A session stop may have its own turn id. Resolve the same authored turn
// as the status row, bounded at the stop so later resumed work stays live.
export function pendingToolTurnAtSessionStop(
  messages: readonly ThreadStatusMessage[],
  stopIndex: number
): string | undefined {
  const turn = lastTurnParts(messages, stopIndex);
  if (!turn?.turnId) return undefined;
  return turn.parts.some(
    part => part.kind === "tool" && part.turnId === turn.turnId && part.status === "running"
  )
    ? turn.turnId
    : undefined;
}
