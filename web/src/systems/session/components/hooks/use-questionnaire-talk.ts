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

function precedingAssistantTurnId(
  messages: readonly AgentMessageSourceMessage[],
  beforeIndex: number
): string | null {
  for (let i = beforeIndex - 1; i >= 0; i -= 1) {
    const candidate = messages[i];
    if (!candidate || candidate.role !== "assistant") return null;
    const turnId = messageTurnId(candidate);
    if (turnId && !turnId.startsWith(CLARIFY_TURN_PREFIX)) return turnId;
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
      // Durable clarify events live on synthetic `clarify:<request_id>` assistant messages.
      // Resolve the enclosing assistant turn first; when one exists, do not fall back to the
      // synthetic ID so an operator start or unloaded prompt vetoes "See the talk".
      if (!ownTurnId || ownTurnId.startsWith(CLARIFY_TURN_PREFIX)) {
        const enclosing = precedingAssistantTurnId(messages, i);
        if (enclosing) return [enclosing];
      }
      return ownTurnId ? [ownTurnId] : [];
    }
  }
  return [];
}

function isClarifyToolPart(part: unknown): part is Record<string, unknown> {
  if (!isRecord(part)) return false;
  const type = stringField(part, "type");
  return (
    (type === "tool-call" && stringField(part, "toolName") === CLARIFY_TOOL_NAME) ||
    type === `tool-${CLARIFY_TOOL_NAME}`
  );
}

/**
 * While the question is live before its durable clarify event lands in `messages`, look for a
 * `compozy__clarify` tool call in the trailing assistant turn only.
 */
function liveClarifyTurnIds(messages: readonly AgentMessageSourceMessage[]): readonly string[] {
  for (let i = messages.length - 1; i >= 0; i -= 1) {
    const message = messages[i];
    if (!message || message.role !== "assistant") break;
    if (!Array.isArray(message.content)) continue;
    for (const part of message.content) {
      if (!isClarifyToolPart(part)) continue;
      const turnId = partTurnId(part, undefined) ?? messageTurnId(message);
      return turnId ? [turnId] : [];
    }
  }
  return [];
}

function clarifyRequestTurnIds(
  messages: readonly AgentMessageSourceMessage[],
  requestId: string
): readonly string[] {
  const durable = durableClarifyTurnIds(messages, requestId);
  return durable.length > 0 ? durable : liveClarifyTurnIds(messages);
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
