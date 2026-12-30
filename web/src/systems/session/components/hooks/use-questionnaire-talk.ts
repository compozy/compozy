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
import { canonicalCompozyToolName } from "@/systems/session/lib/session-terminal-tools";
import {
  SessionDecisionMessagesContext,
  SessionTranscriptMessagesContext,
} from "@/systems/session/lib/session-transcript-thread-context-value";
import { isRecord, partTurnId, stringField } from "@/systems/session/lib/timeline-message-parts";

const EMPTY_MESSAGES: readonly AgentMessageSourceMessage[] = [];
const CLARIFY_TOOL_NAME = "compozy__clarify";
const CLARIFY_TURN_PREFIX = "clarify:";
const PENDING_REQUEST_ID_KEY = "pending_request_id";
const PENDING_REQUEST_ID_NEEDLE = '"pending_request_id"';
const MAX_CLARIFY_JSON_CHARS = 32_768;

const clarifyToolPartIdCache = new WeakMap<object, string | null>();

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
  if (type === `tool-${CLARIFY_TOOL_NAME}`) return true;
  if (type !== "tool-call") return false;
  const toolName = stringField(part, "toolName");
  return (
    toolName === CLARIFY_TOOL_NAME ||
    stringField(part, "canonicalToolId") === CLARIFY_TOOL_NAME ||
    (toolName !== undefined && canonicalCompozyToolName(toolName) === CLARIFY_TOOL_NAME)
  );
}

function parseClarifyObject(value: unknown): Record<string, unknown> | null {
  if (isRecord(value)) return value;
  if (typeof value !== "string") return null;
  if (value.length > MAX_CLARIFY_JSON_CHARS || !value.includes(PENDING_REQUEST_ID_NEEDLE)) {
    return null;
  }
  const trimmed = value.trim();
  if (!trimmed.startsWith("{") || !trimmed.endsWith("}")) return null;
  try {
    const parsed: unknown = JSON.parse(trimmed);
    return isRecord(parsed) ? parsed : null;
  } catch {
    return null;
  }
}

function readPendingRequestId(value: unknown): string | null {
  const record = parseClarifyObject(value);
  return record ? (stringField(record, PENDING_REQUEST_ID_KEY) ?? null) : null;
}

function readEnvelopePendingRequestId(value: unknown): string | null {
  const record = parseClarifyObject(value);
  if (!record) return null;

  const direct = stringField(record, PENDING_REQUEST_ID_KEY);
  if (direct) return direct;

  const structured =
    readPendingRequestId(record.structuredContent) ?? readPendingRequestId(record.structured);
  if (structured) return structured;

  const nestedResult = parseClarifyObject(record.result);
  if (!nestedResult) return null;
  return (
    stringField(nestedResult, PENDING_REQUEST_ID_KEY) ??
    readPendingRequestId(nestedResult.structuredContent) ??
    readPendingRequestId(nestedResult.structured)
  );
}

/**
 * Decode `pending_request_id` from the known `compozy__clarify` tool result shapes:
 * - direct typed `ClarifyAnswer` or MCP `structuredContent` / `structured`
 * - live `raw_output` / `rawOutput`
 * - stored replay envelope (`result.raw.raw_output.result.structuredContent`)
 *
 * Free-text answer fields (`text`, `answers`, `content`) are never inspected.
 */
function decodeClarifyToolPartRequestId(part: Record<string, unknown>): string | null {
  const payload = "result" in part && part.result !== undefined ? part.result : part.output;
  const root = parseClarifyObject(payload);
  if (!root) return null;

  const fromRoot =
    readEnvelopePendingRequestId(root) ??
    readEnvelopePendingRequestId(root.raw_output) ??
    readEnvelopePendingRequestId(root.rawOutput);
  if (fromRoot) return fromRoot;

  const raw = parseClarifyObject(root.raw);
  if (!raw) return null;
  return (
    readEnvelopePendingRequestId(raw) ??
    readEnvelopePendingRequestId(raw.raw_output) ??
    readEnvelopePendingRequestId(raw.rawOutput)
  );
}

function clarifyToolPartRequestId(part: Record<string, unknown>): string | null {
  const cached = clarifyToolPartIdCache.get(part);
  if (cached !== undefined) return cached;
  const decoded = decodeClarifyToolPartRequestId(part);
  clarifyToolPartIdCache.set(part, decoded);
  return decoded;
}

function clarifyToolRelation(
  message: AgentMessageSourceMessage,
  requestId: string
): "match" | "conflict" | "none" {
  if (!Array.isArray(message.content)) return "none";
  let sawTool = false;
  for (const part of message.content) {
    if (!isClarifyToolPart(part)) continue;
    sawTool = true;
    const partRequestId = clarifyToolPartRequestId(part);
    if (partRequestId === null || partRequestId === requestId) return "match";
  }
  return sawTool ? "conflict" : "none";
}

function tiedClarifyToolTurnId(
  messages: readonly AgentMessageSourceMessage[],
  requestId: string
): string | null {
  for (let i = messages.length - 1; i >= 0; i -= 1) {
    const message = messages[i];
    if (!message || message.role !== "assistant" || !Array.isArray(message.content)) continue;
    for (const part of message.content) {
      if (!isClarifyToolPart(part)) continue;
      if (clarifyToolPartRequestId(part) !== requestId) continue;
      const turnId = nonClarifyTurnId(part, message);
      if (turnId) return turnId;
    }
  }
  return null;
}

function enclosingAssistantTurnId(
  messages: readonly AgentMessageSourceMessage[],
  anchorIndex: number,
  requestId: string
): string | null {
  let runStart = anchorIndex;
  while (runStart > 0 && messages[runStart - 1]?.role === "assistant") runStart -= 1;
  let runEnd = anchorIndex;
  while (runEnd + 1 < messages.length && messages[runEnd + 1]?.role === "assistant") runEnd += 1;

  let fallbackTurnId: string | null = null;
  const maxOffset = Math.max(anchorIndex - runStart, runEnd - anchorIndex);
  for (let offset = 0; offset <= maxOffset; offset += 1) {
    const indices =
      offset === 0
        ? [anchorIndex]
        : [anchorIndex - offset, anchorIndex + offset].filter(i => i >= runStart && i <= runEnd);
    for (const idx of indices) {
      const candidate = messages[idx];
      if (!candidate || candidate.role !== "assistant") continue;
      const turnId = nonClarifyTurnId(null, candidate);
      if (!turnId) continue;
      const relation = clarifyToolRelation(candidate, requestId);
      if (relation === "match") return turnId;
      if (relation === "none" && fallbackTurnId === null) fallbackTurnId = turnId;
    }
  }
  return fallbackTurnId;
}

/**
 * Use adjacency only from the first durable `clarify` event of `requestId` with `status === "pending"`.
 * Terminal events (`resolved`, `canceled`, `timed_out`) never link a turn by adjacency.
 */
function pendingClarifyEventTurnId(
  messages: readonly AgentMessageSourceMessage[],
  requestId: string
): string | null {
  for (let i = 0; i < messages.length; i += 1) {
    const message = messages[i];
    if (!message || !Array.isArray(message.content)) continue;
    for (const part of message.content) {
      if (!isClarifyEventPart(part)) continue;
      const view = parseClarifyEvent(part.data);
      if (!view || view.status !== "pending" || view.requestId !== requestId) continue;
      const ownTurnId = partTurnId(part, undefined) ?? messageTurnId(message);
      if (!ownTurnId || ownTurnId.startsWith(CLARIFY_TURN_PREFIX)) {
        const enclosing = enclosingAssistantTurnId(messages, i, requestId);
        if (enclosing) return enclosing;
      }
      return ownTurnId ?? null;
    }
  }
  return null;
}

function clarifyRequestTurnId(
  messages: readonly AgentMessageSourceMessage[],
  requestId: string
): string | null {
  return (
    tiedClarifyToolTurnId(messages, requestId) ?? pendingClarifyEventTurnId(messages, requestId)
  );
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

  const turnId =
    clarifyRequestTurnId(messages, requestId) ??
    (decisionMessages && decisionMessages !== messages
      ? clarifyRequestTurnId(decisionMessages, requestId)
      : null);
  if (!turnId) return null;
  const item = talkOfTurn(index, messages, turnId);
  if (!item) return null;
  return {
    item,
    open: () =>
      drawerStore.trigger.messagesShown({ itemKey: item.key, ring: true, from: "questions" }),
  };
}
