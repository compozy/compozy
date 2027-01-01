// Cluster identity for consecutive runtime markers. Only agent-event payloads
// cluster — never clarification lifecycles, permission records, goal prompts, or
// MCP reload outcomes (interactive/receipt surfaces stay individual rows, and a
// refused reload followed by a successful retry carries the same turn but must
// show both lines). The key is the event type plus the marker/failure kind string
// so only same-kind neighbors merge.

import {
  type AgentEventPayload,
  CLARIFY_EVENT_TYPE,
  isAgentEventPayload,
} from "@compozy/client-core";
import {
  isQuotaMarkerKind,
  isRestartEvent,
  MCP_RELOADED_EVENT_TYPE,
  sessionMessageOrigin,
  type SteerProvenance,
  type SteerProvenanceIndex,
} from "@compozy/client-core/transcript";

import type { SessionTimelineDataPart } from "./session-timeline.logic";

const STEER_MARKER_KINDS = new Set([
  "transcript_marker.prompt_steered",
  "transcript_marker.prompt_superseded",
  "transcript_marker.prompt_accepted",
]);

function isSessionSender(sender: SteerProvenance["sender"]): boolean {
  return sender !== undefined && !("source" in sender);
}

function isSessionSteerPart(data: AgentEventPayload, provenance?: SteerProvenanceIndex): boolean {
  if (provenance) {
    const render = provenance.renderFor(data);
    if (render?.kind === "receipt") {
      return isSessionSender(render.provenance.sender);
    }
    const rawId = data.marker?.evidence?.message_id;
    const messageId = typeof rawId === "string" && rawId.trim().length > 0 ? rawId.trim() : null;
    if (messageId !== null) {
      const resolved = provenance.byMessageId.get(messageId);
      if (resolved) return isSessionSender(resolved.sender);
    }
  }
  return sessionMessageOrigin(data.marker?.evidence) !== null;
}

/**
 * True when an agent event renders a session-origin steer receipt row (not an operator steer,
 * and not a receipt bound to a loaded user message or superseded by a later marker).
 */
export function isSessionSteerReceiptEvent(
  data: AgentEventPayload,
  provenance?: SteerProvenanceIndex
): boolean {
  const kind = data.marker?.kind ?? "";
  if (!STEER_MARKER_KINDS.has(kind)) return false;
  if (provenance) {
    const render = provenance.renderFor(data);
    return render?.kind === "receipt" && isSessionSender(render.provenance.sender);
  }
  return sessionMessageOrigin(data.marker?.evidence) !== null;
}

export function markerClusterKey(
  part: SessionTimelineDataPart,
  provenance?: SteerProvenanceIndex
): string | null {
  if (part.name !== "data-compozy-event") return null;
  const data = part.data;
  if (!isAgentEventPayload(data)) return null;
  if (data.type === CLARIFY_EVENT_TYPE || data.type === MCP_RELOADED_EVENT_TYPE) return null;
  // One restart writes more than one event about a turn. They make one line.
  if (isRestartEvent(data)) return `restart:${data.turn_id ?? ""}`;
  if (data.goal) return null;
  const kind = data.marker?.kind ?? data.failure?.kind ?? "";
  // Each quota wait has its own duration, and each stopped message its own text.
  if (isQuotaMarkerKind(kind)) return null;
  if (STEER_MARKER_KINDS.has(kind)) {
    const lane = isSessionSteerPart(data, provenance) ? "session" : "other";
    return `${data.type}:${kind}:${lane}`;
  }
  return `${data.type}:${kind}`;
}
