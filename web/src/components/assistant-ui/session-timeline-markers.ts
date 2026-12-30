// Cluster identity for consecutive runtime markers. Only agent-event payloads
// cluster — never clarification lifecycles, permission records, goal prompts, or
// MCP reload outcomes (interactive/receipt surfaces stay individual rows, and a
// refused reload followed by a successful retry carries the same turn but must
// show both lines). The key is the event type plus the marker/failure kind string
// so only same-kind neighbors merge.

import { CLARIFY_EVENT_TYPE, isAgentEventPayload } from "@compozy/client-core";
import { MCP_RELOADED_EVENT_TYPE } from "@/systems/session/lib/session-mcp-reload-event";
import { sessionMessageOrigin } from "@/systems/session/lib/session-message-payload";

import type { SessionTimelineDataPart } from "./session-timeline.logic";

const STEER_MARKER_KINDS = new Set([
  "transcript_marker.prompt_steered",
  "transcript_marker.prompt_superseded",
  "transcript_marker.prompt_accepted",
]);

export function markerClusterKey(part: SessionTimelineDataPart): string | null {
  if (part.name !== "data-compozy-event") return null;
  const data = part.data;
  if (!isAgentEventPayload(data)) return null;
  if (data.type === CLARIFY_EVENT_TYPE || data.type === MCP_RELOADED_EVENT_TYPE) return null;
  if (data.goal) return null;
  const kind = data.marker?.kind ?? data.failure?.kind ?? "";
  if (STEER_MARKER_KINDS.has(kind)) {
    const lane = sessionMessageOrigin(data.marker?.evidence) !== null ? "session" : "other";
    return `${data.type}:${kind}:${lane}`;
  }
  return `${data.type}:${kind}`;
}
