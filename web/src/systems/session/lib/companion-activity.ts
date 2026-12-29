import { isAgentEventPayload } from "@compozy/client-core";
import type { OperationResponse } from "@/lib/api-contract";
import type { AgentInstanceReport } from "@/systems/agent";
import { sessionMessageMetadata } from "./session-message-payload";
import type { SessionTranscriptData } from "./session-transcript-query";

export type ActivityDecision = OperationResponse<
  "listAgentInstanceDecisions",
  200
>["decisions"][number];

export interface CompanionActivity {
  reviewing: boolean;
  fullAccess: boolean;
  deliveries: readonly Delivery[];
  decisions: readonly ActivityDecision[];
  subjects: readonly string[];
  loading: boolean;
  failed: boolean;
  rulesUnavailable: boolean;
  saving: boolean;
  saveFailed: boolean;
  loadingMore: boolean;
  loadMore?: () => void;
  onDecisionFilter?: (visible: boolean) => void;
  retry: () => void;
  setRule?: (subject: string, enabled: boolean) => void;
}

interface Delivery {
  id: string;
  request: string;
  quote?: string;
  createdAt: string;
  state: "done" | "waiting" | "blocked" | "needs_you" | "unchecked";
}

export function requestQuotes(data: SessionTranscriptData) {
  const quotes = new Map<string, string>();
  for (const page of data.pages) {
    for (const { message } of page.entries) {
      if (message.role !== "user") continue;
      const authored = sessionMessageMetadata(message.metadata)?.message_id;
      const id = typeof authored === "string" && authored ? authored : message.id;
      const part = message.parts.find(item => item.type === "text" && item.text.trim());
      if (part?.type !== "text" || quotes.has(id)) continue;
      const text = part.text.trim().replace(/\s+/g, " ");
      quotes.set(id, text.length > 100 ? text.slice(0, 99) + "…" : text);
    }
  }
  return quotes;
}

export function requestDeliveries(
  reports: readonly AgentInstanceReport[],
  sessionId?: string,
  quotes?: ReadonlyMap<string, string>
): Delivery[] {
  const latest = new Map<string, Delivery>();
  for (const report of reports) {
    if (report.reason !== "delivery_check" || !report.request_id || !report.origin_session_id)
      continue;
    const state = report.delivery_state;
    if (
      state !== "done" &&
      state !== "waiting" &&
      state !== "blocked" &&
      state !== "needs_you" &&
      state !== "unchecked"
    )
      continue;
    const key = JSON.stringify([report.origin_session_id, report.request_id]);
    const previous = latest.get(key);
    if (previous && Date.parse(previous.createdAt) > Date.parse(report.created_at)) continue;
    latest.set(key, {
      id: report.id,
      request: report.request_id,
      quote: sessionId === report.origin_session_id ? quotes?.get(report.request_id) : undefined,
      createdAt: report.created_at,
      state,
    });
  }
  return Array.from(latest.values()).sort(
    (a, b) => Date.parse(b.createdAt) - Date.parse(a.createdAt)
  );
}

// Only the active turn can own a review. The daemon emits its first marker after two seconds.
export function reviewInProgress(data: SessionTranscriptData, turnId: string): boolean | undefined {
  const entries = data.pages[0]?.entries;
  if (!entries?.length || !turnId) return;
  for (let i = entries.length - 1; i >= 0; i--) {
    const parts = entries[i]?.message.parts;
    if (!parts) continue;
    for (let j = parts.length - 1; j >= 0; j--) {
      const part = parts[j];
      if (part?.type !== "data-compozy-event" || !isAgentEventPayload(part.data)) continue;
      const event = part.data;
      if ((event.runtime?.turn_id || event.turn_id) !== turnId) continue;
      if (event.type === "done" || event.type === "error" || event.type === "canceled")
        return false;
      if (event.type !== "runtime_progress") continue;
      const kind = event.runtime?.last_activity_kind;
      if (kind === "reviewing" || kind === "review_complete") return kind === "reviewing";
    }
  }
}
