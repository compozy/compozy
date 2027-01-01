// Resolves the readable body and wire metadata of each item and moment in the messages drawer from
// the loaded transcript messages and derived text rows. Pure `lib` module: no React or component imports.

import { isRecord } from "../internal/records";
import {
  parseTranscriptRowKey,
  type AgentMessageDerivedText,
  type AgentMessageItem,
  type AgentMessageMoment,
  type AgentMessageSourceMessage,
  type TranscriptRowKey,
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
import { PROMPT_SUPERSEDED_MARKER, type SteerMarkerKind } from "./steer-marker";
import type { SteerProvenance, SteerProvenanceIndex } from "./steer-provenance";
import { partTurnId, stringField, toTimelineParts } from "./timeline-message-parts";

export type AgentMessageDelivery = "pending" | "steered" | "interrupted" | "superseded";

export interface AgentMessageContent {
  text: string;
  plainText: string;
  error: string | null;
  outcome: SessionReplyOutcome | null;
  truncated: boolean;
  mode: SessionMessageMode | null;
  delivery: AgentMessageDelivery | null;
  profileId: string | null;
  timestampMs: number | null;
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
  timestampMs: null,
  sourceMessage: null,
};

function buildContent(
  text: string,
  extra: Partial<Omit<AgentMessageContent, "text" | "plainText">> = {}
): AgentMessageContent {
  return { ...EMPTY_CONTENT, text, plainText: firstPlainLine(text), ...extra };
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
    const raw =
      typeof part === "string"
        ? part
        : isRecord(part) && stringField(part, "type") === "text"
          ? stringField(part, "text")
          : undefined;
    if (raw === undefined) continue;
    const value = seenFirst ? raw : sessionMoveArrivalBubbleText(raw);
    seenFirst = true;
    if (value) segments.push(value);
  }
  return segments.join("\n\n");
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

function rawToolPartError(raw: Record<string, unknown>): string | null {
  return (
    stringField(raw, "errorText")?.trim() ||
    extractErrorText(raw.result) ||
    extractErrorText(raw.output)
  );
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
      if (timelineTool.isError || item.send === "failed")
        error = extractErrorText(timelineTool.result);
    }
    if (
      (text === "" || (error === null && item.send === "failed")) &&
      Array.isArray(message.content)
    ) {
      for (const raw of message.content) {
        if (!isRecord(raw) || !rawToolPartMatches(raw, toolCallId, matchedTurnId, message.id))
          continue;
        if (text === "")
          text = sessionPromptMessageText(raw.args) || sessionPromptMessageText(raw.input);
        if (error === null && (item.send === "failed" || raw.isError === true))
          error = rawToolPartError(raw);
      }
    }
  }

  if (text === "" && owner?.text) text = owner.text;
  if (text === "" && matchedPartId === "" && Array.isArray(message.content)) {
    for (const raw of message.content) {
      if (!isRecord(raw)) continue;
      const fromArgs = sessionPromptMessageText(raw.args) || sessionPromptMessageText(raw.input);
      if (!fromArgs) continue;
      text = fromArgs;
      if (item.send === "failed" && error === null) error = rawToolPartError(raw);
      break;
    }
  }

  return buildContent(text, { error, mode: matchedSent?.mode ?? "queue" });
}

interface ReceiptMarkerInfo {
  messageId: string | null;
  authoredText: string | null;
  delivery: AgentMessageDelivery | null;
  timestampMs: number | null;
}

function markerInfoFromPart(
  data: unknown,
  partTimestamp: string | undefined
): ReceiptMarkerInfo | null {
  if (!isRecord(data) || !isRecord(data.marker)) return null;
  const marker = data.marker;
  const evidence = isRecord(marker.evidence) ? marker.evidence : null;
  const kind = stringField(marker, "kind");
  const steerDelivery = evidence ? stringField(evidence, "steer_delivery") : undefined;
  let delivery: AgentMessageDelivery | null = null;
  if (kind === PROMPT_SUPERSEDED_MARKER) delivery = "superseded";
  else if (steerDelivery === "interrupt_fallback") delivery = "interrupted";
  else if (kind) delivery = "steered";
  return {
    messageId: evidence ? stringField(evidence, "message_id")?.trim() || null : null,
    authoredText: evidence ? stringField(evidence, "authored_text")?.trim() || null : null,
    delivery,
    timestampMs:
      parseTimestamp(stringField(marker, "occurred_at")) ?? parseTimestamp(partTimestamp),
  };
}

function resolveSteerReceipt(
  item: AgentMessageItem,
  message: AgentMessageSourceMessage,
  rowId: string | null,
  steerProvenance: SteerProvenanceIndex
): {
  provenance: SteerProvenance | null;
  info: ReceiptMarkerInfo | null;
} {
  const rawTarget = item.receipt
    ? item.receipt.partId
    : rowId !== null && rowId.startsWith("data:")
      ? rowId.slice(5)
      : rowId;
  const targetPartId = rawTarget && rawTarget.startsWith("data:") ? rawTarget.slice(5) : rawTarget;

  let info: ReceiptMarkerInfo | null = null;
  if (targetPartId) {
    for (const part of toTimelineParts(message)) {
      if (part.kind !== "data" || part.id !== targetPartId) continue;
      info = markerInfoFromPart(part.data, part.timestamp);
      break;
    }
  }

  const receiptMessageId = item.receipt?.messageId ?? info?.messageId ?? null;
  const provenance = receiptMessageId
    ? (steerProvenance.byMessageId.get(receiptMessageId) ?? null)
    : null;
  return { provenance, info };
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
  steerProvenance: SteerProvenanceIndex,
  textByRow?: ReadonlyMap<TranscriptRowKey, AgentMessageDerivedText>
): AgentMessageContent {
  if (item.source === "answer") {
    const derived = textByRow?.get(item.row);
    if (!derived) return EMPTY_CONTENT;
    return buildContent(derived.text, { timestampMs: derived.timestampMs });
  }

  const parsed = parseTranscriptRowKey(item.row);
  if (!parsed) return EMPTY_CONTENT;
  const message = messagesById.get(parsed.messageId);
  if (!message) return EMPTY_CONTENT;

  switch (item.source) {
    case "received": {
      const origin = sessionMessageOrigin(message.metadata);
      const steer = steerProvenance.forMessage(message);
      return buildContent(extractUserText(message.content), {
        delivery: deliveryFromSteer(steer?.kind),
        profileId: origin?.profileId ?? null,
        sourceMessage: message,
      });
    }
    case "steer": {
      const { provenance, info } = resolveSteerReceipt(
        item,
        message,
        parsed.rowId,
        steerProvenance
      );
      const sender = provenance?.sender;
      return buildContent(provenance?.authoredText ?? info?.authoredText ?? "", {
        delivery: deliveryFromSteer(provenance?.kind) ?? info?.delivery ?? "steered",
        profileId: sender && "profileId" in sender ? (sender.profileId ?? null) : null,
        timestampMs: info?.timestampMs ?? null,
      });
    }
    case "sent":
      return resolveSentContent(item, message, parsed.rowId, replyIndex);
    case "reply": {
      const reply = sessionReplyMeta(message.metadata);
      return buildContent(reply?.text ?? "", {
        outcome: reply?.outcome ?? null,
        truncated: reply?.truncated ?? false,
      });
    }
  }
}

/** Resolves the single-line plain text and timestamp of one sticky conversation moment. */
export function resolveAgentMomentContent(
  moment: AgentMessageMoment,
  messagesById: ReadonlyMap<string, AgentMessageSourceMessage>,
  textByRow?: ReadonlyMap<TranscriptRowKey, AgentMessageDerivedText>
): AgentMomentContent {
  if (moment.writer === "agent") {
    const derived = textByRow?.get(moment.row);
    if (!derived) return { text: "", timestampMs: null };
    return {
      text: firstPlainLine(derived.text),
      timestampMs: derived.timestampMs,
    };
  }

  const parsed = parseTranscriptRowKey(moment.row);
  if (!parsed) return { text: "", timestampMs: null };
  const message = messagesById.get(parsed.messageId);
  if (!message) return { text: "", timestampMs: null };
  const text = firstPlainLine(extractUserText(message.content));
  return { text, timestampMs: messageTimestampMs(message) };
}
