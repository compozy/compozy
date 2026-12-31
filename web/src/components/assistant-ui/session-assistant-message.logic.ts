// Whether an assistant message draws anything, and whether it continues the
// agent's run of messages. The daemon splits one agent response into several
// messages around transcript markers, clarifications, permissions, compactions,
// and continuations; presentation joins consecutive drawn assistant messages
// back into one inline rhythm. Each durable message keeps its identity and
// position.

import {
  CLARIFY_EVENT_TYPE,
  isAgentEventPayload,
  isSilentDeliveryCheck,
  normalizePermissionDecision,
  parseClarifyEvent,
  permissionCancellationStatus,
  toPermissionRequest,
} from "@compozy/client-core";
import { getLocale } from "@compozy/i18n";

import {
  transcriptRowKey,
  type AgentMessageIndex,
} from "@/systems/session/lib/agent-message-types";
import { terminalWaitingLead } from "@/systems/session/lib/permission-receipt-copy";
import {
  sessionSendKey,
  sessionSentMessagePart,
} from "@/systems/session/lib/session-message-payload";
import {
  sessionMessageReplyIndex,
  type SessionMessageReplyIndex,
} from "@/systems/session/lib/session-message-replies";
import { sessionMessageWake } from "@/systems/session/lib/session-message-wakes";
import {
  interactionExpiredByRestart,
  permissionOccurrenceKey,
} from "@/systems/session/lib/session-pending-interactions";
import { isQuotaWaitRefusal } from "@/systems/session/lib/provider-error";
import { reportPartData } from "@/systems/session/lib/session-report";
import { assistantMessageHasRenderableContent } from "@/systems/session/lib/session-thinking-state";
import {
  PROMPT_ACCEPTED_MARKER,
  PROMPT_STEERED_MARKER,
  PROMPT_SUPERSEDED_MARKER,
} from "@/systems/session/lib/steer-marker";
import type { SteerProvenanceIndex } from "@/systems/session/lib/steer-provenance";
import { isRecord, stringField } from "@/systems/session/lib/timeline-message-parts";
import type { SessionInteractionRecord } from "@/systems/session/types";

import { agentMessagePartsOf, withoutAgentMessageParts } from "./session-agent-message-parts";
import { queueClearTraceCount } from "./session-queue-trace.logic";
import { isCompozyPermissionData } from "./session-timeline-permissions";

export interface AssistantThreadMessage {
  id: string;
  role: string;
  content?: unknown;
  status?: unknown;
  metadata?: unknown;
}

export type ExpiredInteractionsMap = ReadonlyMap<string, SessionInteractionRecord>;

const STEER_MARKER_KINDS = new Set([
  PROMPT_STEERED_MARKER,
  PROMPT_SUPERSEDED_MARKER,
  PROMPT_ACCEPTED_MARKER,
]);

function isCompozyEventPart(part: Record<string, unknown>): boolean {
  return (
    part.type === "data-compozy-event" || (part.type === "data" && part.name === "compozy-event")
  );
}

function isCompozyPermissionPart(part: Record<string, unknown>): boolean {
  return (
    part.type === "data-compozy-permission" ||
    (part.type === "data" && part.name === "compozy-permission")
  );
}

function steerMarkerData(part: unknown): Record<string, unknown> | null {
  if (!isRecord(part) || !isCompozyEventPart(part)) return null;
  if (!isRecord(part.data) || !isRecord(part.data.marker)) return null;
  return STEER_MARKER_KINDS.has(String(part.data.marker.kind)) ? part.data : null;
}

// Mirrors ClarificationDataPart: a pending question lives on the composer dock
// and draws nothing in the transcript unless the daemon expired it at restart.
function clarifyPartRenders(
  data: Record<string, unknown>,
  expiredInteractions?: ExpiredInteractionsMap
): boolean {
  if (!isAgentEventPayload(data) || data.type !== CLARIFY_EVENT_TYPE) return true;
  const view = parseClarifyEvent(data);
  if (!view) return false;
  if (view.status !== "pending") return true;
  const expired = expiredInteractions?.get(view.requestId);
  return Boolean(expired && interactionExpiredByRestart(expired));
}

// Mirrors PermissionDataPart + PermissionWaitingLine: generic pending asks stay
// dock-only and draw nothing in the transcript until decided, canceled, expired,
// or recognized as a terminal waiting line.
function permissionPartRenders(
  data: unknown,
  expiredInteractions?: ExpiredInteractionsMap
): boolean {
  if (!isCompozyPermissionData(data)) return false;
  if (normalizePermissionDecision(data.decision) !== null) return true;
  if (permissionCancellationStatus(data) !== null) return true;
  const permission = toPermissionRequest(data);
  if (expiredInteractions?.has(permissionOccurrenceKey(permission))) return true;
  return terminalWaitingLead(permission) !== null;
}

function partTurnId(part: Record<string, unknown>, fallback: string): string {
  const own = stringField(part, "turnId") ?? stringField(part, "turn_id");
  if (own) return own;
  if (isRecord(part.data)) {
    const nested = stringField(part.data, "turn_id") ?? stringField(part.data, "turnId");
    if (nested) return nested;
  }
  return fallback;
}

function nonOwnerSessionSendToolCallIds(
  messages: readonly AssistantThreadMessage[],
  message: AssistantThreadMessage
): ReadonlySet<string> | null {
  if (!Array.isArray(message.content)) return null;
  let owners: SessionMessageReplyIndex["owners"] | null = null;
  let skipped: Set<string> | null = null;
  for (const part of message.content) {
    if (!isRecord(part) || typeof part.type !== "string") continue;
    const name = part.type === "data" ? `data-${stringField(part, "name") ?? ""}` : part.type;
    const sent = sessionSentMessagePart(name, part.data);
    if (!sent || sent.toolCallId === "") continue;
    owners ??= sessionMessageReplyIndex(messages).owners;
    const owner = owners.get(sessionSendKey(partTurnId(part, message.id), sent.toolCallId));
    if (owner !== undefined && owner.messageId !== message.id) {
      skipped ??= new Set();
      skipped.add(sent.toolCallId);
    }
  }
  return skipped;
}

/**
 * The message's content without parts that draw nothing of their own in the
 * transcript: bound/superseded steer markers, dock-only pending clarifications
 * and generic pending permissions, folded away-digest reports, delivery checks
 * that ask nothing, and duplicate session-message sends owned by a later message.
 */
export function visibleAssistantContent(
  content: unknown,
  provenance: SteerProvenanceIndex,
  expiredInteractions?: ExpiredInteractionsMap,
  nonOwnerSendIds?: ReadonlySet<string> | null,
  hiddenReportIds?: ReadonlySet<string>
): unknown {
  if (!Array.isArray(content)) return content;
  const visible = content.filter(part => {
    if (!isRecord(part)) return true;
    const steer = steerMarkerData(part);
    if (steer !== null) {
      const render = provenance.renderFor(steer);
      return render === null || render.kind === "legacy" || render.kind === "receipt";
    }
    if (isCompozyEventPart(part) && isRecord(part.data) && part.data.type === CLARIFY_EVENT_TYPE) {
      return clarifyPartRenders(part.data, expiredInteractions);
    }
    if (isCompozyPermissionPart(part)) {
      return permissionPartRenders(part.data, expiredInteractions);
    }
    const report = reportPartData(part);
    if (report !== null) {
      return !isSilentDeliveryCheck(report.payload) && !hiddenReportIds?.has(report.report_id);
    }
    if (nonOwnerSendIds && nonOwnerSendIds.size > 0) {
      if (part.type === "tool-call") {
        const callId = stringField(part, "toolCallId");
        if (callId && nonOwnerSendIds.has(callId)) return false;
      }
      const name =
        part.type === "data" ? `data-${stringField(part, "name") ?? ""}` : String(part.type);
      const sent = sessionSentMessagePart(name, part.data);
      if (sent && nonOwnerSendIds.has(sent.toolCallId)) return false;
    }
    return true;
  });
  return visible.length === content.length ? content : visible;
}

// A steer receipt renders a right-aligned user bubble (or incoming card), not
// an inline agent work row, so it keeps turn-level separation from neighbouring
// assistant messages just like a real UserMessage does.
function isSteerReceiptOnlyContent(
  visibleContent: unknown,
  provenance: SteerProvenanceIndex
): boolean {
  if (!Array.isArray(visibleContent) || visibleContent.length === 0) return false;
  let hasReceipt = false;
  const nonReceiptParts: unknown[] = [];
  for (const part of visibleContent) {
    const steer = steerMarkerData(part);
    if (steer !== null && provenance.renderFor(steer)?.kind === "receipt") {
      hasReceipt = true;
      continue;
    }
    nonReceiptParts.push(part);
  }
  return hasReceipt && !assistantMessageHasRenderableContent(nonReceiptParts);
}

function isQuotaRefusalPart(part: unknown): boolean {
  return (
    isRecord(part) &&
    isCompozyEventPart(part) &&
    isAgentEventPayload(part.data) &&
    isQuotaWaitRefusal(part.data)
  );
}

function messageFailed(message: AssistantThreadMessage): boolean {
  const status = message.status;
  if (!isRecord(status) || status.type !== "incomplete" || status.reason !== "error") return false;
  // A quota refusal starts a wait. The session notice tells it, so the turn draws no empty shell.
  return !(Array.isArray(message.content) && message.content.some(isQuotaRefusalPart));
}

function isAssistantTranscriptMessage(message: AssistantThreadMessage): boolean {
  if (message.role !== "assistant") return false;
  return sessionMessageWake(message.metadata, getLocale()) === null;
}

interface AssistantMessageFacts {
  traceCount: number | null;
  hasRenderableContent: boolean;
  /** Whether `AssistantMessage` mounts a row (no shell without content). */
  renders: boolean;
  /** True when the message only renders steer receipt bubble(s) — a turn boundary. */
  isSteerReceiptOnly: boolean;
  /** True when the message only renders agent-message mark(s) — no copy action, own turn gap. */
  isMarkOnly: boolean;
}

export interface AssistantMessagePlacement {
  traceCount: number | null;
  renders: boolean;
  hasRenderableContent: boolean;
  /** True when the message only renders steer receipt bubble(s) — a turn boundary. */
  isSteerReceiptOnly: boolean;
  /** True when the message only renders agent-message mark(s) — no copy action, own turn gap. */
  isMarkOnly: boolean;
  /** A drawn assistant message sits directly above in the same agent run. */
  joinsPrevious: boolean;
  /** A drawn assistant message sits directly below in the same agent run. */
  joinsNext: boolean;
  /** No drawn message sits below this one in the thread. */
  isTail: boolean;
}

// One index per loaded thread version, provenance, expired-interactions map,
// hidden-reports set, and agent-message index: every mounted message reads its
// neighbours' facts from it instead of re-deriving them, and gets a stable
// placement object back while unchanged.
interface ThreadPlacementIndex {
  provenance: SteerProvenanceIndex;
  expiredInteractions: ExpiredInteractionsMap | undefined;
  hiddenReportIds: ReadonlySet<string> | undefined;
  agentMessages: AgentMessageIndex | null | undefined;
  positions: Map<string, number>;
  facts: Map<number, AssistantMessageFacts>;
  placements: Map<string, AssistantMessagePlacement>;
}

const placementIndexes = new WeakMap<readonly AssistantThreadMessage[], ThreadPlacementIndex>();

function placementIndex(
  messages: readonly AssistantThreadMessage[],
  provenance: SteerProvenanceIndex,
  expiredInteractions?: ExpiredInteractionsMap,
  hiddenReportIds?: ReadonlySet<string>,
  agentMessages?: AgentMessageIndex | null
): ThreadPlacementIndex {
  const cached = placementIndexes.get(messages);
  if (
    cached?.provenance === provenance &&
    cached.expiredInteractions === expiredInteractions &&
    cached.hiddenReportIds === hiddenReportIds &&
    cached.agentMessages === agentMessages
  ) {
    return cached;
  }
  const index: ThreadPlacementIndex = {
    provenance,
    expiredInteractions,
    hiddenReportIds,
    agentMessages,
    positions: new Map(messages.map((message, position) => [message.id, position])),
    facts: new Map(),
    placements: new Map(),
  };
  placementIndexes.set(messages, index);
  return index;
}

function messageFacts(
  messages: readonly AssistantThreadMessage[],
  index: ThreadPlacementIndex,
  position: number
): AssistantMessageFacts {
  const cached = index.facts.get(position);
  if (cached) return cached;
  const message = messages[position]!;
  const traceCount = queueClearTraceCount(messages, position);
  const nonOwnerSendIds = nonOwnerSessionSendToolCallIds(messages, message);
  const agentParts = agentMessagePartsOf(message, index.provenance, index.agentMessages);
  const visible = withoutAgentMessageParts(
    visibleAssistantContent(
      message.content,
      index.provenance,
      index.expiredInteractions,
      nonOwnerSendIds,
      index.hiddenReportIds
    ),
    agentParts.hiddenParts,
    agentParts.hiddenSendIds
  );
  const hasAnchor = agentParts.anchorParts.size > 0;
  const nonMark = hasAnchor
    ? withoutAgentMessageParts(visible, agentParts.anchorParts, agentParts.anchorSendIds)
    : visible;
  const hasRenderableContent = hasAnchor || assistantMessageHasRenderableContent(visible);
  const failed = messageFailed(message);
  const isMarkOnly = !failed && hasAnchor && !assistantMessageHasRenderableContent(nonMark);
  const facts: AssistantMessageFacts = {
    traceCount,
    hasRenderableContent,
    renders: traceCount !== 0 && (hasRenderableContent || failed),
    isSteerReceiptOnly:
      !failed && !isMarkOnly && isSteerReceiptOnlyContent(visible, index.provenance),
    isMarkOnly,
  };
  index.facts.set(position, facts);
  return facts;
}

// The nearest drawn neighbour in one direction continues this agent run when it
// is another drawn assistant message (excluding steer receipt bubbles and marks).
// Any non-assistant message — an operator bubble, another session's card, an
// automated input, or a wake divider — ends the run; non-rendering assistant
// shells and hidden top-level agent messages are stepped over so they never
// break the rhythm.
function joinsNeighbour(
  messages: readonly AssistantThreadMessage[],
  index: ThreadPlacementIndex,
  position: number,
  step: 1 | -1
): boolean {
  for (let at = position + step; at >= 0 && at < messages.length; at += step) {
    const candidate = messages[at]!;
    if (!isAssistantTranscriptMessage(candidate)) {
      if (index.agentMessages?.hidden.has(transcriptRowKey(candidate.id, null))) continue;
      return false;
    }
    const neighbour = messageFacts(messages, index, at);
    if (!neighbour.renders) continue;
    return !neighbour.isSteerReceiptOnly && !neighbour.isMarkOnly;
  }
  return false;
}

// True when no visible message renders after `position` (stepping over trailing
// non-rendering assistant shells and hidden top-level agent messages).
function isTrailingMessage(
  messages: readonly AssistantThreadMessage[],
  index: ThreadPlacementIndex,
  position: number
): boolean {
  for (let at = position + 1; at < messages.length; at += 1) {
    const candidate = messages[at]!;
    if (!isAssistantTranscriptMessage(candidate)) {
      if (index.agentMessages?.hidden.has(transcriptRowKey(candidate.id, null))) continue;
      return false;
    }
    if (messageFacts(messages, index, at).renders) return false;
  }
  return true;
}

const UNPLACED: AssistantMessagePlacement = {
  traceCount: null,
  renders: false,
  hasRenderableContent: false,
  isSteerReceiptOnly: false,
  isMarkOnly: false,
  joinsPrevious: false,
  joinsNext: false,
  isTail: false,
};

// Equal placements share one object, so a delta that moves nothing re-renders no other message.
// Seven flags bound the table at 128 entries; a queue-clear trace carries its own count and stays out.
const sharedPlacements = new Map<number, AssistantMessagePlacement>();

function sharedPlacement(placement: AssistantMessagePlacement): AssistantMessagePlacement {
  if (placement.traceCount !== null) return placement;
  const key =
    Number(placement.renders) |
    (Number(placement.hasRenderableContent) << 1) |
    (Number(placement.isSteerReceiptOnly) << 2) |
    (Number(placement.joinsPrevious) << 3) |
    (Number(placement.joinsNext) << 4) |
    (Number(placement.isTail) << 5) |
    (Number(placement.isMarkOnly) << 6);
  const shared = sharedPlacements.get(key);
  if (shared) return shared;
  sharedPlacements.set(key, placement);
  return placement;
}

/**
 * Whether an assistant message draws, what it draws, and how it sits inside
 * the agent's run of messages. Referentially stable while the placement itself
 * is unchanged, so a selector can return it directly.
 */
export function assistantMessagePlacement(
  messages: readonly AssistantThreadMessage[],
  id: string,
  provenance: SteerProvenanceIndex,
  expiredInteractions?: ExpiredInteractionsMap,
  hiddenReportIds?: ReadonlySet<string>,
  agentMessages?: AgentMessageIndex | null
): AssistantMessagePlacement {
  const index = placementIndex(
    messages,
    provenance,
    expiredInteractions,
    hiddenReportIds,
    agentMessages
  );
  const cached = index.placements.get(id);
  if (cached) return cached;
  const position = index.positions.get(id);
  if (position === undefined) return UNPLACED;
  const facts = messageFacts(messages, index, position);
  const canJoin = facts.renders && !facts.isSteerReceiptOnly && !facts.isMarkOnly;
  const placement = sharedPlacement({
    traceCount: facts.traceCount,
    renders: facts.renders,
    hasRenderableContent: facts.hasRenderableContent,
    isSteerReceiptOnly: facts.isSteerReceiptOnly,
    isMarkOnly: facts.isMarkOnly,
    joinsPrevious: canJoin && joinsNeighbour(messages, index, position, -1),
    joinsNext: canJoin && joinsNeighbour(messages, index, position, 1),
    isTail: facts.renders && isTrailingMessage(messages, index, position),
  });
  index.placements.set(id, placement);
  return placement;
}
