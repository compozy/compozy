import {
  type AgentEventPayload,
  CLARIFY_EVENT_TYPE,
  isAgentEventPayload,
  parseClarifyEvent,
} from "@compozy/client-core";
import { use } from "react";

import {
  AgentMessageIndexContext,
  AgentMessagesDrawerContext,
} from "@/systems/session/contexts/agent-messages-context-value";
import { talkOfTurn } from "@/systems/session/lib/agent-message-index";
import type {
  AgentMessageItem,
  AgentMessageSourceMessage,
} from "@/systems/session/lib/agent-message-types";
import { sessionMessageMetadata } from "@/systems/session/lib/session-message-payload";
import {
  SessionDecisionMessagesContext,
  SessionTranscriptMessagesContext,
} from "@/systems/session/lib/session-transcript-thread-context-value";
import { isRecord, partTurnId, stringField } from "@/systems/session/lib/timeline-message-parts";

const EMPTY_MESSAGES: readonly AgentMessageSourceMessage[] = [];
const CLARIFY_TOOL_NAME = "compozy__clarify";
const CLARIFY_TURN_PREFIX = "clarify:";

export interface QuestionnaireTalkAction {
  item: AgentMessageItem;
  open: () => void;
}

function isClarifyEventPart(
  part: unknown
): part is Record<string, unknown> & { data: AgentEventPayload } {
  if (!isRecord(part)) return false;
  const type = stringField(part, "type");
  const isEvent =
    type === "data-compozy-event" ||
    (type === "data" && stringField(part, "name") === "compozy-event");
  return isEvent && isAgentEventPayload(part.data) && part.data.type === CLARIFY_EVENT_TYPE;
}

function messageTurnId(message: AgentMessageSourceMessage): string | null {
  const custom = sessionMessageMetadata(message.metadata);
  const fromMeta = custom
    ? (stringField(custom, "turn_id") ?? stringField(custom, "turnId"))
    : undefined;
  if (fromMeta) return fromMeta;
  if (Array.isArray(message.content)) {
    for (const part of message.content) {
      if (!isRecord(part)) continue;
      const fromPart = partTurnId(part, undefined);
      if (fromPart) return fromPart;
    }
  }
  return message.id || null;
}

function nonClarifyTurnId(
  part: Record<string, unknown> | null,
  message: AgentMessageSourceMessage
): string | null {
  const fromPart = part ? partTurnId(part, undefined) : undefined;
  if (fromPart && !fromPart.startsWith(CLARIFY_TURN_PREFIX)) return fromPart;
  const fromMessage = messageTurnId(message);
  return fromMessage && !fromMessage.startsWith(CLARIFY_TURN_PREFIX) ? fromMessage : null;
}

function isClarifyToolPart(part: unknown): part is Record<string, unknown> {
  if (!isRecord(part)) return false;
  const type = stringField(part, "type");
  return (
    (type === "tool-call" && stringField(part, "toolName") === CLARIFY_TOOL_NAME) ||
    type === `tool-${CLARIFY_TOOL_NAME}`
  );
}

const REQUEST_ID_WRAPPER_KEYS = [
  "result",
  "output",
  "raw",
  "structuredContent",
  "data",
  "content",
  "text",
] as const;

function extractRequestIdFromValue(value: unknown, depth = 0): string | null {
  if (depth > 5 || value == null) return null;
  if (typeof value === "string") {
    const trimmed = value.trim();
    if (!trimmed.startsWith("{")) return null;
    try {
      return extractRequestIdFromValue(JSON.parse(trimmed) as unknown, depth + 1);
    } catch {
      return null;
    }
  }
  if (Array.isArray(value)) {
    for (const entry of value) {
      const found = extractRequestIdFromValue(entry, depth + 1);
      if (found) return found;
    }
    return null;
  }
  if (!isRecord(value)) return null;
  const direct =
    stringField(value, "pending_request_id") ??
    stringField(value, "pendingRequestId") ??
    stringField(value, "request_id") ??
    stringField(value, "requestId");
  if (direct) return direct;
  for (const key of REQUEST_ID_WRAPPER_KEYS) {
    if (key in value) {
      const nested = extractRequestIdFromValue(value[key], depth + 1);
      if (nested) return nested;
    }
  }
  return null;
}

function clarifyToolPartRequestId(part: Record<string, unknown>): string | null {
  return extractRequestIdFromValue(part);
}

function hasMatchingOrUntiedClarifyTool(
  message: AgentMessageSourceMessage,
  requestId: string
): boolean {
  if (!Array.isArray(message.content)) return false;
  for (const part of message.content) {
    if (!isClarifyToolPart(part)) continue;
    const partRequestId = clarifyToolPartRequestId(part);
    if (partRequestId === null || partRequestId === requestId) return true;
  }
  return false;
}

function hasConflictingClarifyTool(message: AgentMessageSourceMessage, requestId: string): boolean {
  if (!Array.isArray(message.content)) return false;
  let sawClarifyTool = false;
  for (const part of message.content) {
    if (!isClarifyToolPart(part)) continue;
    sawClarifyTool = true;
    const partRequestId = clarifyToolPartRequestId(part);
    if (partRequestId === null || partRequestId === requestId) return false;
  }
  return sawClarifyTool;
}

/**
 * Scan every assistant message (newest first, in any transcript position) for a `compozy__clarify`
 * tool call whose output/result ties directly to `requestId`.
 */
function tiedClarifyToolTurnIds(
  messages: readonly AgentMessageSourceMessage[],
  requestId: string
): readonly string[] {
  for (let i = messages.length - 1; i >= 0; i -= 1) {
    const message = messages[i];
    if (!message || message.role !== "assistant" || !Array.isArray(message.content)) continue;
    for (const part of message.content) {
      if (!isClarifyToolPart(part)) continue;
      if (clarifyToolPartRequestId(part) !== requestId) continue;
      const turnId = nonClarifyTurnId(part, message);
      if (turnId) return [turnId];
    }
  }
  return [];
}

function contiguousAssistantIndices(
  messages: readonly AgentMessageSourceMessage[],
  anchorIndex: number
): readonly number[] {
  let runStart = anchorIndex;
  while (runStart > 0 && messages[runStart - 1]?.role === "assistant") {
    runStart -= 1;
  }
  let runEnd = anchorIndex;
  while (runEnd + 1 < messages.length && messages[runEnd + 1]?.role === "assistant") {
    runEnd += 1;
  }
  const indices: number[] = [];
  const maxOffset = Math.max(anchorIndex - runStart, runEnd - anchorIndex);
  for (let offset = 0; offset <= maxOffset; offset += 1) {
    if (offset === 0) {
      indices.push(anchorIndex);
      continue;
    }
    if (anchorIndex - offset >= runStart) indices.push(anchorIndex - offset);
    if (anchorIndex + offset <= runEnd) indices.push(anchorIndex + offset);
  }
  return indices;
}

function enclosingAssistantTurnId(
  messages: readonly AgentMessageSourceMessage[],
  anchorIndex: number,
  requestId: string
): string | null {
  const candidates = contiguousAssistantIndices(messages, anchorIndex);
  for (const idx of candidates) {
    const candidate = messages[idx];
    if (!candidate || candidate.role !== "assistant") continue;
    const turnId = nonClarifyTurnId(null, candidate);
    if (turnId && hasMatchingOrUntiedClarifyTool(candidate, requestId)) return turnId;
  }
  for (const idx of candidates) {
    const candidate = messages[idx];
    if (!candidate || candidate.role !== "assistant") continue;
    if (hasConflictingClarifyTool(candidate, requestId)) continue;
    const turnId = nonClarifyTurnId(null, candidate);
    if (turnId) return turnId;
  }
  return null;
}

function durableClarifyTurnIds(
  messages: readonly AgentMessageSourceMessage[],
  requestId: string
): readonly string[] {
  for (let i = messages.length - 1; i >= 0; i -= 1) {
    const message = messages[i];
    if (!message || !Array.isArray(message.content)) continue;
    for (const part of message.content) {
      if (!isClarifyEventPart(part)) continue;
      const view = parseClarifyEvent(part.data);
      const partRequestId = view?.requestId ?? part.data.request_id;
      if (partRequestId !== requestId) continue;
      const ownTurnId = partTurnId(part, undefined) ?? messageTurnId(message);
      // Durable clarify events live on synthetic `clarify:<request_id>` assistant messages that
      // can land before, after, or ahead of the assistant turn holding `compozy__clarify`.
      // Resolve the enclosing non-clarify turn first; only fall back to `clarify:<request_id>`
      // when no enclosing assistant turn has landed yet.
      if (!ownTurnId || ownTurnId.startsWith(CLARIFY_TURN_PREFIX)) {
        const enclosing = enclosingAssistantTurnId(messages, i, requestId);
        if (enclosing) return [enclosing];
      }
      return ownTurnId ? [ownTurnId] : [];
    }
  }
  return [];
}

function clarifyRequestTurnIds(
  messages: readonly AgentMessageSourceMessage[],
  requestId: string
): readonly string[] {
  const tied = tiedClarifyToolTurnIds(messages, requestId);
  return tied.length > 0 ? tied : durableClarifyTurnIds(messages, requestId);
}

/**
 * The first agent message that started or joined the turn of `requestId`, and a callback that
 * opens the messages drawer at it with a ring. Null when no drawer/index is active, the operator
 * started the turn, or the starting message is not loaded.
 */
export function useQuestionnaireTalk(requestId: string): QuestionnaireTalkAction | null {
  const drawerStore = use(AgentMessagesDrawerContext);
  const index = use(AgentMessageIndexContext);
  const transcriptMessages = use(SessionTranscriptMessagesContext);
  const decisionMessages = use(SessionDecisionMessagesContext);
  if (!drawerStore || !index) return null;
  const messages = transcriptMessages ?? decisionMessages ?? EMPTY_MESSAGES;
  if (messages.length === 0) return null;

  let turnIds = clarifyRequestTurnIds(messages, requestId);
  if (turnIds.length === 0 && decisionMessages && decisionMessages !== messages) {
    turnIds = clarifyRequestTurnIds(decisionMessages, requestId);
  }
  for (const turnId of turnIds) {
    const item = talkOfTurn(index, messages, turnId);
    if (item) {
      return {
        item,
        open: () =>
          drawerStore.trigger.messagesShown({ itemKey: item.key, ring: true, from: "questions" }),
      };
    }
  }
  return null;
}
