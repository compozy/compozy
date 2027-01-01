import { isAgentEventPayload } from "@compozy/client-core";
import { sessionMessageMetadata } from "@compozy/client-core/transcript";

import type { OperationResponse } from "@/lib/api-contract";
import type { AgentInstanceReport } from "@/systems/agent";
import type { SessionMessage } from "../types";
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

export interface Delivery {
  id: string;
  request: string;
  quote?: string;
  createdAt: string;
  state: "done" | "waiting" | "blocked" | "needs_you" | "unchecked";
  /** What the check found missing, and the next step that it names. */
  gap?: string;
  nextAction?: string;
}

type ReportedDelivery = Delivery & { originSessionId: string };

function requestQuote(message: SessionMessage) {
  const part = message.parts.find(item => item.type === "text" && item.text.trim());
  if (part?.type !== "text") return;
  const text = part.text.trim().replace(/\s+/g, " ");
  return text.length > 100 ? text.slice(0, 99) + "…" : text;
}

export function withRequestQuotes(
  data: SessionTranscriptData,
  deliveries: readonly ReportedDelivery[],
  sessionId: string | undefined
): readonly Delivery[] {
  if (!deliveries.length || !sessionId) return deliveries;
  const pending = new Set<string>();
  for (const row of deliveries) {
    if (row.originSessionId === sessionId) pending.add(row.request);
  }
  if (!pending.size) return deliveries;
  const quotes = new Map<string, string>();
  for (const page of data.pages) {
    for (const { message } of page.entries) {
      if (message.role !== "user") continue;
      const authored = sessionMessageMetadata(message.metadata)?.message_id;
      const id = typeof authored === "string" && authored ? authored : message.id;
      if (!pending.has(id)) continue;
      const quote = requestQuote(message);
      if (!quote) continue;
      quotes.set(id, quote);
      pending.delete(id);
      if (!pending.size) break;
    }
    if (!pending.size) break;
  }
  if (!quotes.size) return deliveries;
  return deliveries.map(row =>
    row.originSessionId === sessionId && quotes.has(row.request)
      ? { ...row, quote: quotes.get(row.request) }
      : row
  );
}

export function requestDeliveries(reports: readonly AgentInstanceReport[]): ReportedDelivery[] {
  const latest = new Map<string, ReportedDelivery>();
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
      originSessionId: report.origin_session_id,
      createdAt: report.created_at,
      state,
      ...(report.gap ? { gap: report.gap } : {}),
      ...(report.next_action ? { nextAction: report.next_action } : {}),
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
