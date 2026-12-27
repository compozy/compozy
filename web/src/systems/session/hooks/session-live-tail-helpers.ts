import {
  parseSessionMoveEvent,
  type AgentEventPayload,
  type SessionMoveEvent,
} from "@compozy/client-core";

import { MCP_CHANGED_EVENT_TYPE, MCP_RELOADED_EVENT_TYPE } from "../lib/session-mcp-reload-event";
import { isSessionErrorEvent } from "../lib/runtime-activity-notice";
import type { SessionTranscriptData } from "../lib/session-transcript-query";
import type {
  NormalizedSessionTranscriptEntry,
  SessionEventPayload,
  SessionMessage,
} from "../types";
import type { SessionLiveTailFrame } from "./session-live-tail-store-contract";

/** The reads outside the transcript that a frame wakes. */
type SessionLiveTailWakeSignals = Pick<
  SessionLiveTailFrame,
  "containsClarification" | "containsMCPChange" | "moveEvents"
>;

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

export function entriesContainSurface(entries: readonly unknown[] | undefined): boolean {
  return (
    entries?.some(entry => {
      if (!isRecord(entry) || !isRecord(entry.message) || !Array.isArray(entry.message.parts))
        return false;
      return entry.message.parts.some(
        (part: unknown) => isRecord(part) && part.type === "data-compozy-surface"
      );
    }) ?? false
  );
}

/**
 * A patch and a later full turn can carry the same event. Only the first frame that carries an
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
        const indexes = isRecord(entry.parts_patch) ? entry.parts_patch.indexes : null;
        const position = Array.isArray(indexes) ? indexes[partIndex] : partIndex;
        if (typeof position !== "number" || !isNew(entry.start_sequence, position, event)) continue;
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

// A patch depends on exactly one acknowledged revision. Never advance the
// cursor from a missing base, a damaged part list, or an incomplete update.
export function expandTranscriptPatches(
  data: SessionTranscriptData | undefined,
  entries: NormalizedSessionTranscriptEntry[]
): NormalizedSessionTranscriptEntry[] | null {
  if (!entries.some(entry => entry.parts_patch)) return entries;
  const previousByStart = new Map<number, NormalizedSessionTranscriptEntry>();
  for (const previous of data?.pages[0]?.entries ?? []) {
    previousByStart.set(previous.start_sequence, previous);
  }
  const expanded: NormalizedSessionTranscriptEntry[] = [];
  for (const entry of entries) {
    const { parts_patch: patch, ...full } = entry;
    if (!patch) {
      expanded.push(entry);
      continue;
    }
    const previous = previousByStart.get(entry.start_sequence);
    if (
      !previous ||
      previous.message.id !== entry.message.id ||
      previous.message.role !== entry.message.role
    )
      return null;
    if (previous.sequence >= entry.sequence) continue;
    if (
      previous.sequence !== patch.base_sequence ||
      previous.message.parts.length !== patch.base_count ||
      !Array.isArray(patch.indexes) ||
      patch.indexes.length !== entry.message.parts.length ||
      !patch.indexes.length
    )
      return null;
    const parts = previous.message.parts.slice();
    let last = -1;
    for (const [i, part] of entry.message.parts.entries()) {
      const index = patch.indexes[i];
      if (
        typeof index !== "number" ||
        !Number.isSafeInteger(index) ||
        index <= last ||
        index > parts.length
      )
        return null;
      last = index;
      const before = parts[index];
      if (before && (part.type === "text" || part.type === "reasoning")) {
        if (before.type !== part.type) return null;
        parts[index] = { ...part, text: before.text + part.text };
      } else {
        parts[index] = part;
      }
    }
    if (parts.length !== patch.part_count) return null;
    expanded.push({ ...full, message: { ...entry.message, parts } });
  }
  return expanded;
}
