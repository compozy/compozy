// Per-message typed facts, peer builders and deep-equality checks for the agent message index.
// Cached per message object so a streaming delta to the live message only parses that one message.

import { CLARIFY_EVENT_TYPE, isAgentEventPayload } from "@compozy/client-core";
import { getLocale } from "@compozy/i18n";

import type { AgentMessagePeer, AgentMessageSourceMessage } from "./agent-message-types";
import {
  isRuntimeActivityEvent,
  isSessionErrorEvent,
  isSilentTranscriptMarker,
  isTranscriptMarkerEvent,
} from "./runtime-activity-notice";
import { MCP_RELOADED_EVENT_TYPE } from "./session-mcp-reload-event";
import {
  isOperatorPrompt,
  sessionMessageMetadata,
  sessionMessageOrigin,
  sessionReplyMeta,
  sessionSendKey,
  sessionSentMessagePart,
  type SessionMessageOrigin,
  type SessionReplyMeta,
  type SessionSentCallState,
  type SessionSentMessagePart,
} from "./session-message-payload";
import type { SessionReplyPeer } from "./session-message-replies";
import { sentReplies, type ReplyRecipient } from "./session-sent-replies";
import type {
  SessionTimelineDataPart,
  SessionTimelinePart,
  SessionTimelineToolPart,
} from "./session-timeline-parts";
import type { SessionTurnOutcomes } from "./session-turn-outcomes";
import { isRecord, stringField, toTimelineParts } from "./timeline-message-parts";

export interface SentPartFact {
  part: SessionSentMessagePart;
  sendKey: string;
  turnId: string | undefined;
  state: SessionSentCallState;
  requestedReply: boolean;
  timestampMs: number | null;
}

export interface SteerClusterFact {
  firstData: object;
  count: number;
  timestampMs: number | null;
  turnId: string | undefined;
}

export interface MessageIndexFacts {
  authoredId: string;
  turnId: string | null;
  timestampMs: number | null;
  origin: SessionMessageOrigin | null;
  operator: boolean;
  reply: SessionReplyMeta | null;
  sentReplies: readonly ReplyRecipient[];
  sentByRowId: ReadonlyMap<string, SentPartFact>;
  steerByRowId: ReadonlyMap<string, SteerClusterFact>;
  textTimestampByRowId: ReadonlyMap<string, number | null>;
  turnIds: ReadonlySet<string>;
  statusRunning: boolean;
  liveTextOrReasoningTurns: ReadonlySet<string>;
  runningToolTurns: ReadonlySet<string>;
}

const EMPTY_SENT = new Map<string, SentPartFact>();
const EMPTY_STEER = new Map<string, SteerClusterFact>();
const EMPTY_TIMESTAMPS = new Map<string, number | null>();
const EMPTY_SET: ReadonlySet<string> = new Set();

const factsByMessage = new WeakMap<object, MessageIndexFacts>();

function parseTimestampMs(raw: string | undefined): number | null {
  if (!raw) return null;
  const parsed = Date.parse(raw);
  return Number.isFinite(parsed) ? parsed : null;
}

function isStreamingPartState(state: string | undefined): boolean {
  return state === "running" || state === "streaming";
}

function toolNotifyOnComplete(args: Record<string, unknown> | undefined): boolean {
  if (!args) return false;
  if (args.notify_on_complete === true) return true;
  return isRecord(args.arguments) && args.arguments.notify_on_complete === true;
}

function sentCallState(
  part: SessionSentMessagePart,
  tool: SessionTimelineToolPart | null
): SessionSentCallState {
  if (tool?.isError) return "failed";
  if (tool?.status === "running") return "sending";
  return part.state;
}

// Mirrors `isProgressTick` in `session-timeline.logic.ts` so consecutive same-kind steer markers
// separated only by progress ticks produce the same cluster count as `deriveBaseRows`.
function isInvisibleEventPart(part: SessionTimelineDataPart): boolean {
  if (part.name !== "data-compozy-event") return false;
  const data = part.data;
  if (!isAgentEventPayload(data)) return false;
  if (data.type === "runtime_progress") return true;
  if (data.type === CLARIFY_EVENT_TYPE || data.type === MCP_RELOADED_EVENT_TYPE) return false;
  if (isTranscriptMarkerEvent(data)) return isSilentTranscriptMarker(data, getLocale());
  if (isSessionErrorEvent(data) || isRuntimeActivityEvent(data)) return false;
  return true;
}

function steerClusterKey(part: SessionTimelineDataPart): string | null {
  if (part.name !== "data-compozy-event" || !isAgentEventPayload(part.data)) return null;
  if (part.data.goal) return null;
  const kind = part.data.marker?.kind;
  if (
    kind !== "transcript_marker.prompt_steered" &&
    kind !== "transcript_marker.prompt_superseded" &&
    kind !== "transcript_marker.prompt_accepted"
  ) {
    return null;
  }
  const lane = sessionMessageOrigin(part.data.marker?.evidence) !== null ? "session" : "other";
  return `${part.data.type}:${kind}:${lane}`;
}

function steerTimestampMs(part: SessionTimelineDataPart): number | null {
  if (isRecord(part.data) && isRecord(part.data.marker)) {
    const occurred = parseTimestampMs(stringField(part.data.marker, "occurred_at"));
    if (occurred !== null) return occurred;
  }
  return parseTimestampMs(part.timestamp);
}

function extractAssistantPartFacts(
  message: AgentMessageSourceMessage,
  parts: readonly SessionTimelinePart[]
) {
  const subagentSendKeys = new Set<string>();
  const toolsBySendKey = new Map<string, SessionTimelineToolPart>();
  const rawSentParts: { part: SessionTimelineDataPart; sent: SessionSentMessagePart }[] = [];
  const turnIds = new Set<string>();
  const liveTextOrReasoningTurns = new Set<string>();
  const runningToolTurns = new Set<string>();
  const textTimestampByRowId = new Map<string, number | null>();
  let latestPartMs: number | null = null;

  for (const part of parts) {
    const ms = parseTimestampMs(part.timestamp);
    if (ms !== null && (latestPartMs === null || ms > latestPartMs)) latestPartMs = ms;
    if (part.turnId) turnIds.add(part.turnId);
    if (part.kind === "tool") {
      const key = sessionSendKey(part.turnId, part.toolCallId);
      if (part.parentToolCallId) {
        subagentSendKeys.add(key);
        continue;
      }
      toolsBySendKey.set(key, part);
      if (part.status === "running" && part.turnId) runningToolTurns.add(part.turnId);
      continue;
    }
    if (part.kind === "text") {
      textTimestampByRowId.set(`text:${part.id}`, ms);
      if (!part.parentToolCallId && isStreamingPartState(part.state) && part.turnId) {
        liveTextOrReasoningTurns.add(part.turnId);
      }
      continue;
    }
    if (part.kind === "reasoning") {
      if (!part.parentToolCallId && isStreamingPartState(part.state) && part.turnId) {
        liveTextOrReasoningTurns.add(part.turnId);
      }
      continue;
    }
    if (part.kind !== "data" || part.parentToolCallId) continue;
    const sent = sessionSentMessagePart(part.name, part.data);
    if (sent) rawSentParts.push({ part, sent });
  }

  // Keep the latest part per sendKey, matching `partitionSessionMessageParts` deduplication.
  const dataBySendKey = new Map<
    string,
    { part: SessionTimelineDataPart; sent: SessionSentMessagePart }
  >();
  for (const entry of rawSentParts) {
    const { part, sent } = entry;
    if (sent.toolCallId && subagentSendKeys.has(sessionSendKey(part.turnId, sent.toolCallId))) {
      continue;
    }
    const sendKey = sessionSendKey(part.turnId ?? message.id, sent.toolCallId || part.id);
    dataBySendKey.set(sendKey, entry);
  }

  const sentByRowId = new Map<string, SentPartFact>();
  for (const [sendKey, { part, sent }] of dataBySendKey) {
    const tool = sent.toolCallId
      ? (toolsBySendKey.get(sessionSendKey(part.turnId, sent.toolCallId)) ?? null)
      : null;
    sentByRowId.set(`session-message:${sent.toolCallId || part.id}`, {
      part: sent,
      sendKey,
      turnId: part.turnId,
      state: sentCallState(sent, tool),
      requestedReply: sent.replyWatchId !== null || toolNotifyOnComplete(tool?.args),
      timestampMs:
        parseTimestampMs(part.timestamp) ?? parseTimestampMs(tool?.timestamp) ?? latestPartMs,
    });
  }

  const steerByRowId = new Map<string, SteerClusterFact>();
  for (let index = 0; index < parts.length; index += 1) {
    const part = parts[index]!;
    if (part.kind !== "data" || part.parentToolCallId) continue;
    const key = steerClusterKey(part);
    if (!key) continue;
    let count = 1;
    let cursor = index + 1;
    while (cursor < parts.length) {
      const next = parts[cursor]!;
      if (next.parentToolCallId) {
        cursor += 1;
        continue;
      }
      if (next.kind === "data" && isInvisibleEventPart(next)) {
        cursor += 1;
        continue;
      }
      if (next.kind === "data" && next.turnId === part.turnId && steerClusterKey(next) === key) {
        count += 1;
        cursor += 1;
        continue;
      }
      break;
    }
    if (isRecord(part.data)) {
      steerByRowId.set(`data:${part.id}`, {
        firstData: part.data,
        count,
        timestampMs: steerTimestampMs(part),
        turnId: part.turnId,
      });
    }
    index = cursor - 1;
  }

  return {
    sentByRowId: sentByRowId.size > 0 ? sentByRowId : EMPTY_SENT,
    steerByRowId: steerByRowId.size > 0 ? steerByRowId : EMPTY_STEER,
    textTimestampByRowId: textTimestampByRowId.size > 0 ? textTimestampByRowId : EMPTY_TIMESTAMPS,
    turnIds: turnIds.size > 0 ? turnIds : EMPTY_SET,
    liveTextOrReasoningTurns:
      liveTextOrReasoningTurns.size > 0 ? liveTextOrReasoningTurns : EMPTY_SET,
    runningToolTurns: runningToolTurns.size > 0 ? runningToolTurns : EMPTY_SET,
    latestPartMs,
  };
}

/** Cached per-message facts; settled messages hit the WeakMap across stream deltas. */
export function messageIndexFacts(message: AgentMessageSourceMessage): MessageIndexFacts {
  const cached = factsByMessage.get(message);
  if (cached) return cached;
  const custom = sessionMessageMetadata(message.metadata);
  const authoredId = (custom ? stringField(custom, "message_id")?.trim() : undefined) || message.id;
  const turnId = (custom ? stringField(custom, "turn_id")?.trim() : undefined) || null;
  const reply = sessionReplyMeta(message.metadata);
  const origin = !reply && message.role === "user" ? sessionMessageOrigin(message.metadata) : null;
  const operator = !reply && message.role === "user" && isOperatorPrompt(message.metadata);
  const answers = message.role === "assistant" ? sentReplies(custom?.sent_replies) : [];
  const metaMs = parseTimestampMs(custom ? stringField(custom, "timestamp") : undefined);

  if (message.role !== "assistant") {
    let partMs: number | null = null;
    if (metaMs === null && Array.isArray(message.content)) {
      for (const part of toTimelineParts(message)) {
        const ms = parseTimestampMs(part.timestamp);
        if (ms !== null && (partMs === null || ms > partMs)) partMs = ms;
      }
    }
    const facts: MessageIndexFacts = {
      authoredId,
      turnId,
      timestampMs: metaMs ?? partMs,
      origin,
      operator,
      reply,
      sentReplies: answers,
      sentByRowId: EMPTY_SENT,
      steerByRowId: EMPTY_STEER,
      textTimestampByRowId: EMPTY_TIMESTAMPS,
      turnIds: turnId ? new Set([turnId]) : EMPTY_SET,
      statusRunning: false,
      liveTextOrReasoningTurns: EMPTY_SET,
      runningToolTurns: EMPTY_SET,
    };
    factsByMessage.set(message, facts);
    return facts;
  }

  const assistant = extractAssistantPartFacts(message, toTimelineParts(message));
  const turnIds = turnId ? new Set([...assistant.turnIds, turnId]) : assistant.turnIds;
  const statusRunning =
    isRecord(message.status) && stringField(message.status, "type") === "running";
  const facts: MessageIndexFacts = {
    authoredId,
    turnId,
    timestampMs: metaMs ?? assistant.latestPartMs,
    origin: null,
    operator: false,
    reply,
    sentReplies: answers,
    sentByRowId: assistant.sentByRowId,
    steerByRowId: assistant.steerByRowId,
    textTimestampByRowId: assistant.textTimestampByRowId,
    turnIds,
    statusRunning,
    liveTextOrReasoningTurns: assistant.liveTextOrReasoningTurns,
    runningToolTurns: assistant.runningToolTurns,
  };
  factsByMessage.set(message, facts);
  return facts;
}

/** True when an assistant message has an active, un-ended turn. */
export function assistantMessageIsRunning(
  facts: MessageIndexFacts,
  turnOutcomes: SessionTurnOutcomes
): boolean {
  if (facts.statusRunning || facts.liveTextOrReasoningTurns.size > 0) return true;
  for (const turnId of facts.runningToolTurns) {
    if (!turnOutcomes.has(turnId)) return true;
  }
  return false;
}

export function peerFromOrigin(origin: SessionMessageOrigin): AgentMessagePeer {
  return {
    sessionId: origin.sessionId,
    workspaceId: origin.workspaceId,
    agentName: origin.agentName,
    titleAtSend: origin.titleAtSend,
    ...(origin.computerId ? { computerId: origin.computerId } : {}),
    ...(origin.computerName ? { computerName: origin.computerName } : {}),
  };
}

export function peerFromReply(reply: SessionReplyMeta): AgentMessagePeer {
  return {
    sessionId: reply.targetSessionId,
    workspaceId: reply.targetWorkspaceId,
    agentName: reply.targetAgentName,
    titleAtSend: reply.targetTitle ?? null,
    ...(reply.computerId ? { computerId: reply.computerId } : {}),
    ...(reply.computerName ? { computerName: reply.computerName } : {}),
  };
}

export function peerFromSent(
  sent: SessionSentMessagePart,
  remoteTarget: SessionReplyMeta | undefined
): AgentMessagePeer {
  const computerId = remoteTarget?.computerId ?? sent.targetComputerId ?? sent.targetComputer;
  const computerName = remoteTarget?.computerName ?? sent.targetComputerName ?? sent.targetComputer;
  return {
    sessionId: sent.targetSessionId,
    workspaceId: sent.targetWorkspaceId || remoteTarget?.targetWorkspaceId || "",
    agentName: remoteTarget?.targetAgentName ?? null,
    titleAtSend: remoteTarget?.targetTitle ?? null,
    ...(computerId ? { computerId } : {}),
    ...(computerName ? { computerName } : {}),
  };
}

export function peerFromRecipient(recipient: ReplyRecipient): AgentMessagePeer {
  return {
    sessionId: recipient.sender_session_id,
    workspaceId: recipient.sender_workspace_id,
    agentName: recipient.sender_agent_name?.trim() || null,
    titleAtSend: recipient.sender_title?.trim() || null,
    ...(recipient.sender_computer_id ? { computerId: recipient.sender_computer_id } : {}),
    ...(recipient.sender_computer_name ? { computerName: recipient.sender_computer_name } : {}),
  };
}

export function peerIdentityKey(peer: SessionReplyPeer): string {
  const device = peer.computerId ? "" : (peer.computerName ?? "");
  return JSON.stringify([peer.computerId ?? "", device, peer.sessionId]);
}
