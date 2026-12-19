import { getLocale } from "@compozy/i18n";
import * as m from "@compozy/i18n/messages/loops";
import {
  isLoopRequestDecision,
  isLoopRequestKind,
  isLoopRequestState,
  LOOP_REQUEST_KIND_TITLE,
  LOOP_REQUEST_NEAR_EXPIRY_SIGNAL,
  LOOP_REQUEST_STATE_SIGNAL,
  LOOP_REQUEST_WAIT_SENTENCE,
  type LoopRequestDecision,
  type LoopRequestKind,
  type LoopRequestState,
  type LoopSignal,
} from "./loop-request-vocabulary";
import type { LoopRequest, LoopRunStatus } from "../types";
import { isTerminalLoopStatus } from "./loop-formatters";
import { humanizeLoopNodeId } from "./loop-node-labels";

const NEAR_EXPIRY_WINDOW_MS = 60 * 60 * 1000;

export interface LoopRequestView {
  request: LoopRequest;
  kind: LoopRequestKind;
  state: LoopRequestState;
  title: string;

  waitSentence: string;
  signal: LoopSignal;

  isAnswerable: boolean;

  decisions: LoopRequestDecision[];

  laneLabel: string;
  /** Which step is asking, and from which round. */
  originLabel: string;
  expiry: LoopRequestExpiry | null;

  resolution: LoopRequestResolution | null;
}

/** Stable identity for a request across refreshes: generation, node, and lane. */
export function loopRequestKey(
  request: Pick<LoopRequest, "generation" | "node_id" | "item_index">
): string {
  return `${request.generation}:${request.node_id}:${request.item_index}`;
}

export interface LoopRequestExpiry {
  at: string;
  remainingMs: number;

  label: string;
  isNearExpiry: boolean;
  isPast: boolean;
}

export interface LoopRequestResolution {
  decision: string;
  actorKind: string;
  actorId: string;
  at: string;
}

function narrowKind(value: string): LoopRequestKind {
  return isLoopRequestKind(value) ? value : "ask";
}

function narrowState(value: string): LoopRequestState {
  return isLoopRequestState(value) ? value : "pending";
}

function remainingLabel(remainingMs: number, locale = getLocale()): string {
  if (remainingMs <= 0) return m.loops_expired({}, { locale });
  const minutes = Math.floor(remainingMs / 60_000);
  if (minutes < 60) return m.loops_expires_value_m({ value: Math.max(1, minutes) }, { locale });
  const hours = Math.floor(minutes / 60);
  if (hours < 48) return m.loops_expires_hours_h({ hours }, { locale });
  return m.loops_expires_value_d({ value: Math.floor(hours / 24) }, { locale });
}

export function loopRequestExpiry(
  expiresAt: string | null | undefined,
  nowMs: number,
  locale = getLocale()
) {
  if (!expiresAt) return null;
  const at = Date.parse(expiresAt);
  if (Number.isNaN(at)) return null;
  const remainingMs = at - nowMs;
  return {
    at: expiresAt,
    remainingMs,
    label: remainingLabel(remainingMs, locale),
    isNearExpiry: remainingMs > 0 && remainingMs <= NEAR_EXPIRY_WINDOW_MS,
    isPast: remainingMs <= 0,
  } satisfies LoopRequestExpiry;
}

function resolutionOf(request: LoopRequest): LoopRequestResolution | null {
  const at = request.answered_at ?? request.resolved_at ?? "";
  if (!at && !request.answered_decision && !request.actor_id) return null;
  return {
    decision: request.answered_decision ?? "",
    actorKind: request.actor_kind ?? "",
    actorId: request.actor_id ?? "",
    at,
  };
}

/**
 * Who is asking, and from where.
 *
 * `_uiux.md` requires the needs-you card to say "what is asked, who asks,
 * choices, expiry", and the card said everything but who — the asking step and
 * its round were on the wire and never rendered. The step id is humanised
 * because this card is in the default read, where the same rule keeps machine
 * ids out. The request kind stays off this line: `LOOP_REQUEST_KIND_TITLE`
 * already says it in words above, and the raw enum is exactly what the copy
 * rule bans.
 */
function originLabelOf(request: LoopRequest, locale = getLocale()): string {
  const parts: string[] = [];
  if (request.node_id) parts.push(humanizeLoopNodeId(request.node_id));
  if (request.generation > 0)
    parts.push(m.loops_round_generation({ generation: request.generation }, { locale }));
  return parts.join(" · ");
}

export function projectLoopRequest(
  request: LoopRequest,
  { nowMs, runStatus }: { nowMs: number; runStatus?: LoopRunStatus },
  locale = getLocale()
): LoopRequestView {
  const kind = narrowKind(request.kind);
  const state = narrowState(request.state);
  const expiry = loopRequestExpiry(request.expires_at, nowMs, locale);
  const runTerminated = runStatus !== undefined && isTerminalLoopStatus(runStatus);
  const isAnswerable = state === "pending" && !runTerminated;
  const signal =
    isAnswerable && expiry?.isNearExpiry
      ? LOOP_REQUEST_NEAR_EXPIRY_SIGNAL(locale)
      : LOOP_REQUEST_STATE_SIGNAL(locale)[state];
  return {
    request,
    kind,
    state,
    title: LOOP_REQUEST_KIND_TITLE(locale)[kind],
    waitSentence: LOOP_REQUEST_WAIT_SENTENCE(locale)[kind],
    signal,
    isAnswerable,
    decisions: request.decisions.filter(isLoopRequestDecision),
    laneLabel:
      request.item_index > 0
        ? m.loops_lane_item_index({ item_index: request.item_index }, { locale })
        : "",
    originLabel: originLabelOf(request, locale),
    expiry,
    resolution: state === "pending" ? null : resolutionOf(request),
  };
}

export function loopRequestDecisionSchema(
  request: LoopRequest,
  decision: LoopRequestDecision
): unknown {
  switch (decision) {
    case "edit":
      return request.edit_schema;
    case "respond":
      return request.kind === "ask" ? request.expect : request.respond_schema;
    default:
      return undefined;
  }
}

export function loopRequestDecisionCarriesPayload(decision: LoopRequestDecision): boolean {
  return decision === "edit" || decision === "respond";
}

export function loopRequestsForNode(
  requests: readonly LoopRequest[],
  nodeId: string
): LoopRequest[] {
  return requests.filter(entry => entry.node_id === nodeId);
}

export function pendingLoopRequestCount(requests: readonly LoopRequest[]): number {
  return requests.filter(entry => entry.state === "pending").length;
}
