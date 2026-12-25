import {
  parseSessionMoveEvent,
  type AgentEventPayload,
  type SessionMoveEvent,
} from "@compozy/client-core";

import { MCP_CHANGED_EVENT_TYPE, MCP_RELOADED_EVENT_TYPE } from "../lib/session-mcp-reload-event";
import { isSessionErrorEvent } from "../lib/runtime-activity-notice";
import type { SessionEventPayload, SessionMessage } from "../types";
import type { SessionLiveTailFrame } from "./session-live-tail-store-contract";

/** The reads outside the transcript that a frame wakes. */
type SessionLiveTailWakeSignals = Pick<
  SessionLiveTailFrame,
  "containsClarification" | "containsMCPChange" | "moveEvents"
>;

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

/**
 * Reads the wake signals from the frames of one tail. Each frame carries its complete running turn,
 * so an event comes back in every later frame of that turn. Only the first frame that carries an
 * event wakes its reader. The event is evidence only: the reader always rereads the exact record.
 */
export function createWakeSignalReader(): (
  entries: readonly unknown[] | undefined
) => SessionLiveTailWakeSignals {
  const reported = new Set<string>();
  // The daemon gives an event part no ID. Its place in the transcript and its time identify it.
  const isNew = (position: unknown, partIndex: number, event: Record<string, unknown>) => {
    const key = [position, partIndex, event.type, event.timestamp].join("|");
    if (reported.has(key)) return false;
    reported.add(key);
    return true;
  };
  return entries => {
    const moveEvents: SessionMoveEvent[] = [];
    let containsClarification = false;
    let containsMCPChange = false;
    for (const entry of entries ?? []) {
      if (!isRecord(entry) || !isRecord(entry.message) || !Array.isArray(entry.message.parts)) {
        continue;
      }
      for (const [partIndex, part] of entry.message.parts.entries()) {
        if (!isRecord(part) || part.type !== "data-compozy-event" || !isRecord(part.data)) continue;
        const event = part.data;
        const isClarification = event.type === "clarify";
        const isMCPChange =
          event.type === MCP_CHANGED_EVENT_TYPE || event.type === MCP_RELOADED_EVENT_TYPE;
        const moveEvent = parseSessionMoveEvent(event);
        if (!isClarification && !isMCPChange && !moveEvent) continue;
        if (!isNew(entry.start_sequence, partIndex, event)) continue;
        containsClarification ||= isClarification;
        containsMCPChange ||= isMCPChange;
        if (moveEvent) moveEvents.push(moveEvent);
      }
    }
    return { containsClarification, containsMCPChange, moveEvents };
  };
}

function terminalFailureText(payload: SessionEventPayload): string | null {
  const failureSummary = payload.failure?.summary?.trim();
  if (failureSummary) {
    return failureSummary;
  }
  const stopDetail = payload.stop_detail?.trim();
  return stopDetail && stopDetail.length > 0 ? stopDetail : null;
}

/**
 * The transcript notice of a stop that is a failure. Any other stop gets none: the status row reads
 * it from the session record, and an entry that draws nothing would hide the reply above it.
 */
export function terminalFailureMessage(
  payload: SessionEventPayload,
  fallbackSessionId: string
): SessionMessage | null {
  const detail = terminalFailureText(payload);
  if (!detail) {
    return null;
  }
  const sessionID = payload.session_id || fallbackSessionId;
  const event: AgentEventPayload = {
    type: "error",
    session_id: sessionID,
    timestamp: payload.timestamp,
    stop_reason: payload.stop_reason,
    error: detail,
    failure: payload.failure ?? undefined,
  };
  if (!isSessionErrorEvent(event)) return null;
  return {
    id: `session-stopped-${sessionID}`,
    role: "assistant",
    parts: [{ type: "data-compozy-event", data: event }],
  } as SessionMessage;
}
