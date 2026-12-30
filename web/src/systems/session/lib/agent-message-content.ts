// Resolves the readable body and wire metadata of each item and moment in the messages drawer from
// the loaded transcript messages. Pure `lib` module: no React or component imports.

import type {
  AgentMessageItem,
  AgentMessageMoment,
  AgentMessageSourceMessage,
  TranscriptRowKey,
} from "./agent-message-types";
import { markdownLineToPlainText } from "./markdown-plain-text";
import {
  SESSION_MESSAGE_PART_NAME,
  sessionMessageOrigin,
  sessionPromptMessageText,
  sessionReplyMeta,
  sessionSendKey,
  sessionSentMessagePart,
  type SessionMessageMode,
  type SessionReplyOutcome,
} from "./session-message-payload";
import type { SessionMessageReplyIndex } from "./session-message-replies";
import { sessionMoveArrivalBubbleText } from "./session-move-arrival";
import type { SteerMarkerKind } from "./steer-marker";
import type { SteerProvenance, SteerProvenanceIndex } from "./steer-provenance";
import { isRecord, partTurnId, stringField, toTimelineParts } from "./timeline-message-parts";

export type AgentMessageDelivery = "pending" | "steered" | "interrupted" | "superseded";

export interface ParsedTranscriptRowKey {
  messageId: string;
  rowId: string | null;
}

export interface AgentMessageContent {
  text: string;
  plainText: string;
  error: string | null;
  outcome: SessionReplyOutcome | null;
  truncated: boolean;
  mode: SessionMessageMode | null;
  delivery: AgentMessageDelivery | null;
  profileId: string | null;
  sourceMessage: AgentMessageSourceMessage | null;
}

export interface AgentMomentContent {
  text: string;
  timestampMs: number | null;
}

const EMPTY_CONTENT: AgentMessageContent = {
  text: "",
  plainText: "",
  error: null,
  outcome: null,
  truncated: false,
  mode: null,
  delivery: null,
  profileId: null,
  sourceMessage: null,
};

/** Parses the JSON tuple produced by `transcriptRowKey`. Returns `null` on malformed keys. */
export function parseTranscriptRowKey(row: TranscriptRowKey): ParsedTranscriptRowKey | null {
  try {
    const parsed: unknown = JSON.parse(row);
    if (!Array.isArray(parsed) || parsed.length !== 2) return null;
    const [messageId, rowId] = parsed;
    if (typeof messageId !== "string" || (typeof rowId !== "string" && rowId !== null)) {
      return null;
    }
    return { messageId, rowId };
  } catch {
    return null;
  }
}

/** Lookup table from rendered thread message ID to its message object. */
export function indexMessagesById(
  messages: readonly AgentMessageSourceMessage[]
): ReadonlyMap<string, AgentMessageSourceMessage> {
  const byId = new Map<string, AgentMessageSourceMessage>();
  for (const message of messages) {
    if (message.id) byId.set(message.id, message);
  }
  return byId;
}

/** First non-empty line of a markdown body as plain text, for quotes and moments. */
export function firstPlainLine(text: string): string {
  for (const raw of text.split(/\r?\n/u)) {
    const plain = markdownLineToPlainText(raw);
    if (plain !== "") return plain;
  }
  return "";
}

function deliveryFromSteer(kind: SteerMarkerKind | undefined): AgentMessageDelivery | null {
  switch (kind) {
    case "injected":
    case "pending_injection":
    case "pending_boundary":
      return "steered";
    case "interrupt_fallback":
      return "interrupted";
    case "superseded":
      return "superseded";
    default:
      return null;
  }
}

function parseTimestamp(value: string | undefined): number | null {
  if (!value) return null;
  const parsed = Date.parse(value);
  return Number.isNaN(parsed) ? null : parsed;
}

function extractUserText(content: unknown): string {
  if (typeof content === "string") return sessionMoveArrivalBubbleText(content);
  if (!Array.isArray(content)) return "";
  const segments: string[] = [];
  let seenFirst = false;
  for (const part of content) {
    if (typeof part === "string") {
      const value = seenFirst ? part : sessionMoveArrivalBubbleText(part);
      seenFirst = true;
      if (value) segments.push(value);
      continue;
    }
    if (!isRecord(part) || stringField(part, "type") !== "text") continue;
    const raw = stringField(part, "text");
    if (raw === undefined) continue;
    const value = seenFirst ? raw : sessionMoveArrivalBubbleText(raw);
    seenFirst = true;
    if (value) segments.push(value);
  }
  return segments.join("\n\n");
}

function extractAssistantText(
  message: AgentMessageSourceMessage,
  rowId: string | null
): { text: string; timestampMs: number | null } {
  const parts = toTimelineParts(message);
  const targetPartId = rowId !== null && rowId.startsWith("text:") ? rowId.slice(5) : rowId;
  if (targetPartId !== null) {
    const start = parts.findIndex(part => part.kind === "text" && part.id === targetPartId);
    if (start >= 0) {
      const first = parts[start]!;
      const pieces: string[] = [];
      let timestampMs = parseTimestamp(first.timestamp);
      for (let index = start; index < parts.length; index += 1) {
        const part = parts[index]!;
        if (part.kind !== "text") break;
        if (part.turnId !== first.turnId || part.parentToolCallId !== first.parentToolCallId) {
          break;
        }
        pieces.push(part.text);
        const nextTs = parseTimestamp(part.timestamp);
        if (nextTs !== null) timestampMs = nextTs;
      }
      return { text: pieces.join(""), timestampMs };
    }
  }
  const segments: string[] = [];
  let timestampMs: number | null = null;
  for (const part of parts) {
    if (part.kind !== "text") continue;
    if (part.text) segments.push(part.text);
    const nextTs = parseTimestamp(part.timestamp);
    if (nextTs !== null) timestampMs = nextTs;
  }
  return { text: segments.join("\n\n"), timestampMs };
}

function extractErrorText(result: unknown): string | null {
  if (isRecord(result)) {
    const error = result.error;
    if (isRecord(error)) return stringField(error, "message")?.trim() || null;
    const message = stringField(result, "error")?.trim() || stringField(result, "message")?.trim();
    if (message) return message;
  }
  return typeof result === "string" && result.trim() !== "" ? result.trim() : null;
}

function rawToolPartMatches(
  part: Record<string, unknown>,
  toolCallId: string,
  turnId: string | undefined,
  messageId: string
): boolean {
  const type = stringField(part, "type");
  if (type !== "tool-call" && type !== "dynamic-tool" && !type?.startsWith("tool-")) return false;
  const partCallId = stringField(part, "toolCallId");
  if (partCallId !== toolCallId) return false;
  if (!turnId) return true;
  const rawTurnId = partTurnId(part, messageId);
  return rawTurnId === undefined || rawTurnId === turnId;
}

function resolveSentContent(
  item: AgentMessageItem,
  message: AgentMessageSourceMessage,
  rowId: string | null,
  replyIndex: SessionMessageReplyIndex
): AgentMessageContent {
  const parts = toTimelineParts(message);
  let matchedPartId = "";
  let matchedTurnId: string | undefined;
  let matchedSent: ReturnType<typeof sessionSentMessagePart> = null;

  for (const part of parts) {
    if (part.kind !== "data" || part.name !== SESSION_MESSAGE_PART_NAME) continue;
    const sent = sessionSentMessagePart(part.name, part.data);
    if (!sent) continue;
    const expectedRowId = `session-message:${sent.toolCallId || part.id}`;
    if (
      rowId === null ||
      rowId === expectedRowId ||
      rowId === part.id ||
      rowId === sent.toolCallId
    ) {
      matchedSent = sent;
      matchedPartId = part.id;
      matchedTurnId = part.turnId;
      break;
    }
  }

  const toolCallId = matchedSent?.toolCallId ?? "";
  const sendKey = toolCallId ? sessionSendKey(matchedTurnId ?? message.id, toolCallId) : "";
  const owner = sendKey ? replyIndex.owners.get(sendKey) : undefined;

  let text = "";
  let error: string | null = null;

  if (toolCallId) {
    const timelineTool = parts.find(
      part =>
        part.kind === "tool" &&
        part.toolCallId === toolCallId &&
        (!matchedTurnId || !part.turnId || part.turnId === matchedTurnId)
    );
    if (timelineTool?.kind === "tool") {
      text = sessionPromptMessageText(timelineTool.args);
      if (timelineTool.isError || item.send === "failed") {
        error = extractErrorText(timelineTool.result);
      }
    }

    if (
      (text === "" || (error === null && item.send === "failed")) &&
      Array.isArray(message.content)
    ) {
      for (const raw of message.content) {
        if (!isRecord(raw) || !rawToolPartMatches(raw, toolCallId, matchedTurnId, message.id)) {
          continue;
        }
        if (text === "") {
          text = sessionPromptMessageText(raw.args) || sessionPromptMessageText(raw.input);
        }
        if (error === null && (item.send === "failed" || raw.isError === true)) {
          error =
            stringField(raw, "errorText")?.trim() ||
            extractErrorText(raw.result) ||
            extractErrorText(raw.output);
        }
      }
    }
  }

  if (text === "" && owner?.text) {
    text = owner.text;
  }

  if (text === "" && matchedPartId === "" && Array.isArray(message.content)) {
    for (const raw of message.content) {
      if (!isRecord(raw)) continue;
      const fromArgs = sessionPromptMessageText(raw.args) || sessionPromptMessageText(raw.input);
      if (fromArgs) {
        text = fromArgs;
        if (item.send === "failed" && error === null) {
          error =
            stringField(raw, "errorText")?.trim() ||
            extractErrorText(raw.result) ||
            extractErrorText(raw.output);
        }
        break;
      }
    }
  }

  return {
    ...EMPTY_CONTENT,
    text,
    plainText: firstPlainLine(text),
    error,
    mode: matchedSent?.mode ?? "queue",
  };
}

function markerMessageIdFromPart(data: unknown): {
  messageId: string | null;
  authoredText: string | null;
} | null {
  if (!isRecord(data) || !isRecord(data.marker)) return null;
  const evidence = isRecord(data.marker.evidence) ? data.marker.evidence : null;
  if (!evidence) return null;
  return {
    messageId: stringField(evidence, "message_id")?.trim() || null,
    authoredText: stringField(evidence, "authored_text")?.trim() || null,
  };
}

function resolveSteerProvenance(
  item: AgentMessageItem,
  message: AgentMessageSourceMessage,
  rowId: string | null,
  steerProvenance: SteerProvenanceIndex
): { provenance: SteerProvenance | null; fallbackText: string } {
  const parts = toTimelineParts(message);
  const targetPartId = rowId !== null && rowId.startsWith("data:") ? rowId.slice(5) : rowId;
  let fallbackText = "";
  for (const part of parts) {
    if (part.kind !== "data") continue;
    if (targetPartId !== null && part.id !== targetPartId) continue;
    const info = markerMessageIdFromPart(part.data);
    if (!info) continue;
    if (info.authoredText && fallbackText === "") fallbackText = info.authoredText;
    if (info.messageId) {
      const bound = steerProvenance.byMessageId.get(info.messageId);
      if (bound) return { provenance: bound, fallbackText };
    }
  }

  const peerSessionId = item.peers[0]?.sessionId;
  for (const provenance of steerProvenance.byMessageId.values()) {
    if (provenance.sender && "sessionId" in provenance.sender) {
      if (peerSessionId && provenance.sender.sessionId === peerSessionId) {
        return { provenance, fallbackText };
      }
    }
  }
  return { provenance: null, fallbackText };
}

function messageTimestampMs(message: AgentMessageSourceMessage): number | null {
  const metadata = isRecord(message.metadata) ? message.metadata : null;
  const custom = metadata && isRecord(metadata.custom) ? metadata.custom : metadata;
  const fromMeta = parseTimestamp(custom ? stringField(custom, "timestamp") : undefined);
  if (fromMeta !== null) return fromMeta;

  let latest: number | null = null;
  for (const part of toTimelineParts(message)) {
    const ts = parseTimestamp(part.timestamp);
    if (ts !== null && (latest === null || ts > latest)) latest = ts;
  }
  return latest;
}

/** Resolves the display body and metadata of one drawer item from the loaded thread messages. */
export function resolveAgentMessageContent(
  item: AgentMessageItem,
  messagesById: ReadonlyMap<string, AgentMessageSourceMessage>,
  replyIndex: SessionMessageReplyIndex,
  steerProvenance: SteerProvenanceIndex
): AgentMessageContent {
  const parsed = parseTranscriptRowKey(item.row);
  if (!parsed) return EMPTY_CONTENT;
  const message = messagesById.get(parsed.messageId);
  if (!message) return EMPTY_CONTENT;

  switch (item.source) {
    case "received": {
      const text = extractUserText(message.content);
      const origin = sessionMessageOrigin(message.metadata);
      const steer = steerProvenance.forMessage(message);
      return {
        ...EMPTY_CONTENT,
        text,
        plainText: firstPlainLine(text),
        delivery: deliveryFromSteer(steer?.kind),
        profileId: origin?.profileId ?? null,
        sourceMessage: message,
      };
    }
    case "steer": {
      const { provenance, fallbackText } = resolveSteerProvenance(
        item,
        message,
        parsed.rowId,
        steerProvenance
      );
      const text = provenance?.authoredText ?? fallbackText;
      const profileId =
        provenance?.sender && "profileId" in provenance.sender
          ? (provenance.sender.profileId ?? null)
          : null;
      return {
        ...EMPTY_CONTENT,
        text,
        plainText: firstPlainLine(text),
        delivery: deliveryFromSteer(provenance?.kind) ?? "steered",
        profileId,
      };
    }
    case "sent":
      return resolveSentContent(item, message, parsed.rowId, replyIndex);
    case "reply": {
      const reply = sessionReplyMeta(message.metadata);
      const text = reply?.text ?? "";
      return {
        ...EMPTY_CONTENT,
        text,
        plainText: firstPlainLine(text),
        outcome: reply?.outcome ?? null,
        truncated: reply?.truncated ?? false,
      };
    }
    case "answer": {
      const { text } = extractAssistantText(message, parsed.rowId);
      return {
        ...EMPTY_CONTENT,
        text,
        plainText: firstPlainLine(text),
      };
    }
  }
}

/** Resolves the single-line plain text and timestamp of one sticky conversation moment. */
export function resolveAgentMomentContent(
  moment: AgentMessageMoment,
  messagesById: ReadonlyMap<string, AgentMessageSourceMessage>
): AgentMomentContent {
  const parsed = parseTranscriptRowKey(moment.row);
  if (!parsed) return { text: "", timestampMs: null };
  const message = messagesById.get(parsed.messageId);
  if (!message) return { text: "", timestampMs: null };

  if (moment.writer === "operator") {
    const text = firstPlainLine(extractUserText(message.content));
    return { text, timestampMs: messageTimestampMs(message) };
  }
  const extracted = extractAssistantText(message, parsed.rowId);
  return {
    text: firstPlainLine(extracted.text),
    timestampMs: extracted.timestampMs ?? messageTimestampMs(message),
  };
}
