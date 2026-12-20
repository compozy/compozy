// Share the transcript's projection without importing the session window and panel host.
import { type Locale, getLocale } from "@compozy/i18n";
import {
  deriveToolRowStatus,
  hasToolInput,
  isAgentEventPayload,
  resolveToolResult,
} from "@/systems/session/lib/message-parts";
import { isProviderFailureMarker } from "@/systems/session/lib/provider-error";
import { toThreadMessageLikes } from "@/systems/session/lib/session-thread-repository";
import type {
  SessionTimelinePart,
  SessionTimelineToolPart,
} from "@/systems/session/lib/session-timeline-parts";
import {
  flattenTranscriptMessages,
  transcriptPageFromResponse,
} from "@/systems/session/lib/session-transcript-query";
import {
  deriveTurnOutcomes,
  type SessionTurnOutcomes,
} from "@/systems/session/lib/session-turn-outcomes";
import {
  isRecord,
  stringField,
  toTimelineParts,
} from "@/systems/session/lib/timeline-message-parts";
import { toolHeadingName } from "@/systems/session/lib/tool-labels";
import type { NormalizedSessionTranscriptResponse, SessionMessage } from "@/systems/session/types";

export const MEMBER_ACTIVITY_LIMIT = 24;

interface ActivityPoint {
  id: string;
  timestamp?: string;
}

export interface MemberCall extends ActivityPoint {
  name: string;
  state: "Running" | "Completed" | "Failed" | "Interrupted" | "Denied" | "Waiting";
}

export type MemberActivityRow = ActivityPoint &
  (
    | { kind: "tools"; calls: MemberCall[] }
    | { kind: "input" | "reply"; text: string }
    | { kind: "error" }
  );

export function failedCall(call: MemberCall) {
  return call.state === "Failed" || call.state === "Denied";
}

function callState(
  part: SessionTimelineToolPart,
  outcomes: SessionTurnOutcomes,
  live: boolean
): MemberCall["state"] {
  if (part.state === "output-denied") return "Denied";
  const ended = !live || outcomes.has(part.turnId ?? "");
  if (part.status === "interrupted" || (ended && part.status === "running")) return "Interrupted";
  // A provider can report a result successfully while the tool itself failed.
  const { status } = deriveToolRowStatus({
    toolError: part.isError,
    toolResult: resolveToolResult(part.result),
    resultReceived: part.status === "settled",
    hasInput: hasToolInput(part.args),
    turnSettled: ended,
  });
  if (status === "failed") return "Failed";
  if (part.status === "settled") return "Completed";
  return part.state === "approval-requested" ? "Waiting" : "Running";
}

function visibleMessage(message: SessionMessage) {
  if (isRecord(message.metadata) && message.metadata.synthetic) return false;
  return message.role === "user" || message.role === "assistant";
}

// Whitelist display fields. Never forward tool titles, arguments, output, event payloads
// or reasoning to React, even for failed calls.
function messageRows(
  message: SessionMessage,
  outcomes: SessionTurnOutcomes,
  live: boolean,
  locale: Locale = getLocale()
) {
  const rows: MemberActivityRow[] = [];
  const timestamp = isRecord(message.metadata)
    ? stringField(message.metadata, "timestamp")
    : undefined;
  const [thread] = toThreadMessageLikes([message], locale);
  const parts = toTimelineParts({ id: message.id, content: thread?.content });
  for (const part of parts) {
    if (part.parentToolCallId) continue;
    const point = {
      id: `${message.id}:${part.partIndex ?? part.id}`,
      timestamp: part.timestamp ?? timestamp,
    };
    appendPart(rows, part, point, message.role, outcomes, live);
  }
  return rows;
}

function appendPart(
  rows: MemberActivityRow[],
  part: SessionTimelinePart,
  point: ActivityPoint,
  role: SessionMessage["role"],
  outcomes: SessionTurnOutcomes,
  live: boolean
) {
  if (part.kind === "text" && part.text.trim()) {
    const text = part.text.trim();
    rows.push({
      ...point,
      kind: role === "user" ? "input" : "reply",
      text: text.length > 600 ? text.slice(0, 600) + "…" : text,
    });
  } else if (part.kind === "tool") {
    const call = {
      ...point,
      name: toolHeadingName(part.toolName),
      state: callState(part, outcomes, live),
    };
    const last = rows.at(-1);
    if (last?.kind === "tools") last.calls.push(call);
    else rows.push({ ...point, kind: "tools", calls: [call] });
  } else if (
    part.kind === "data" &&
    part.name === "data-compozy-event" &&
    isActivityError(part.data)
  ) {
    rows.push({ ...point, kind: "error" });
  }
}

function isActivityError(data: unknown) {
  return isAgentEventPayload(data) && (data.type === "error" || isProviderFailureMarker(data));
}

export function memberActivity(
  response: NormalizedSessionTranscriptResponse,
  live: boolean,
  locale: Locale = getLocale()
) {
  const entries = response.entries.slice(-MEMBER_ACTIVITY_LIMIT);
  const messages = flattenTranscriptMessages({
    pages: [transcriptPageFromResponse({ ...response, entries })],
    pageParams: [undefined],
  }).filter(visibleMessage);
  const outcomes = deriveTurnOutcomes(
    messages.map(message => ({ role: message.role, content: message.parts }))
  );
  return {
    epoch: response.epoch,
    generation: response.generation,
    partial: response.has_older || entries.length < response.entries.length,
    rows: messages.flatMap(message => messageRows(message, outcomes, live, locale)),
  };
}

export type ActivityFilter = "All" | "Tools" | "Errors";

export function activityRows(rows: MemberActivityRow[], filter: ActivityFilter) {
  if (filter === "All") return rows;
  if (filter === "Tools") return rows.filter(row => row.kind === "tools");
  return rows.flatMap((row): MemberActivityRow[] => {
    if (row.kind === "error") return [row];
    if (row.kind !== "tools") return [];
    const calls = row.calls.filter(failedCall);
    return calls.length ? [{ ...row, calls }] : [];
  });
}
