import {
  isAgentEventPayload,
  isClarifyEventData,
  isCompactionItemData,
  isSessionReportData,
} from "@compozy/client-core";
import {
  agentMessageIndex,
  isFileMutationUnverifiedEvent,
  isOperatorPrompt,
  isSessionErrorEvent,
  MCP_RELOADED_EVENT_TYPE,
  parseTranscriptRowKey,
  sessionMessageOrigin,
  sessionMessageReplyIndex,
  sessionReplyMeta,
  sessionSendKey,
  sessionSentMessagePart,
  steerProvenanceForMessages,
  summarizeAgentMessageMark,
  toTimelineParts,
  type AgentMessageIndex,
  type AgentMessageRow,
  type AgentMessageSourceMessage,
  type SessionMessageReplyIndex,
  type SteerProvenanceIndex,
  type TranscriptRowKey,
} from "@compozy/client-core/transcript";

import type { TranscriptMessage, TranscriptMessagePart } from "@/data/sessions";

import { automaticApproval } from "./receipt-model";
import { messageMetadata, SESSION_MESSAGE_PART, wakeRow } from "./session-message-model";
import { isToolPart, toolPartName } from "./tool-identity";
import type { MarkRow } from "./transcript-rows";
import { asRecord, instantOf, isRecord } from "./values";

type TimelinePart = ReturnType<typeof toTimelineParts>[number];
type DataPart = Extract<TimelinePart, { kind: "data" }>;

const MESSAGE: readonly AgentMessageRow[] = [{ rowId: null, class: "message" }];
const ENDS_MARK: readonly AgentMessageRow[] = [{ rowId: null, class: "ends-mark" }];

/** A call in the form that the shared index reads. The other parts already have it. */
function sourcePart(part: TranscriptMessagePart): unknown {
  if (!isToolPart(part)) return part;
  const isError = part.state === "output-error";
  return {
    ...part,
    type: "tool-call",
    toolName: toolPartName(part),
    args: asRecord(part.input),
    result: isError ? { error: part.errorText } : part.output,
    isError,
  };
}

// The index keeps its work by message object, so each message has one source object.
const sources = new WeakMap<TranscriptMessage, AgentMessageSourceMessage>();

function sourceOf(message: TranscriptMessage): AgentMessageSourceMessage {
  let source = sources.get(message);
  if (!source) {
    source = {
      id: message.id,
      role: message.role,
      content: message.parts.map(sourcePart),
      metadata: { custom: messageMetadata(message) },
    };
    sources.set(message, source);
  }
  return source;
}

const ends = (rowId: string): AgentMessageRow => ({ rowId, class: "ends-mark" });
const neutral = (rowId: string): AgentMessageRow => ({ rowId, class: "neutral" });

function eventRowClass(part: DataPart, rowId: string, steers: SteerProvenanceIndex) {
  const { data } = part;
  if (!isAgentEventPayload(data)) return neutral(rowId);
  const steer = steers.renderFor(data);
  if (steer) {
    if (steer.kind !== "receipt") return neutral(rowId);
    const { sender } = steer.provenance;
    if (!sender || "source" in sender) return ends(rowId);
    const occurredAt = instantOf(asRecord(asRecord(data).marker).occurred_at);
    const receipt = {
      partId: part.id,
      timestampMs: occurredAt ?? instantOf(part.timestamp),
      turnId: part.turnId,
      provenance: steer.provenance,
    };
    return { rowId, class: "message", receipts: [receipt] } satisfies AgentMessageRow;
  }
  const speaks =
    isClarifyEventData(data) ||
    isSessionErrorEvent(data) ||
    data.type === MCP_RELOADED_EVENT_TYPE ||
    isFileMutationUnverifiedEvent(data);
  return speaks ? ends(rowId) : neutral(rowId);
}

function dataRowClass(
  message: AgentMessageSourceMessage,
  part: DataPart,
  replies: SessionMessageReplyIndex,
  steers: SteerProvenanceIndex
): AgentMessageRow {
  const rowId = `data:${part.id}`;
  switch (part.name) {
    case SESSION_MESSAGE_PART: {
      const sent = sessionSentMessagePart(part.name, part.data);
      if (!sent) return neutral(rowId);
      const sentRowId = `session-message:${sent.toolCallId || part.id}`;
      // A queued prompt can split a call into two messages. One of them shows the message.
      const owner = replies.owners.get(sessionSendKey(part.turnId ?? message.id, sent.toolCallId));
      if (sent.toolCallId !== "" && owner && owner.messageId !== message.id)
        return neutral(sentRowId);
      return { rowId: sentRowId, class: "message" };
    }
    case "data-compozy-event":
      return eventRowClass(part, rowId, steers);
    case "data-compozy-permission":
      return automaticApproval(part.data) ? neutral(rowId) : ends(rowId);
    case "data-compozy-report":
      return isSessionReportData(part.data) ? ends(rowId) : neutral(rowId);
    case "data-compozy-compaction":
      return isCompactionItemData(part.data) ? ends(rowId) : neutral(rowId);
    case "data-compozy-component":
      return ends(rowId);
    default:
      return neutral(rowId);
  }
}

/** The rows of one message as the index counts them: agent messages, own text, and what ends a mark. */
function indexRows(
  message: AgentMessageSourceMessage,
  replies: SessionMessageReplyIndex,
  steers: SteerProvenanceIndex
): readonly AgentMessageRow[] {
  if (sessionReplyMeta(message.metadata)) return MESSAGE;
  const { synthetic } = asRecord(message.metadata?.custom);
  if (isRecord(synthetic) && wakeRow(synthetic, message.id, "en")) return ENDS_MARK;
  if (message.role === "user") {
    const fromSession =
      !isOperatorPrompt(message.metadata) && sessionMessageOrigin(message.metadata) !== null;
    return fromSession ? MESSAGE : ENDS_MARK;
  }
  if (message.role !== "assistant") return [];
  const rows = new Map<string, AgentMessageRow>();
  const add = (row: AgentMessageRow) => {
    // A send reports its progress in more than one part, and all of them are one message.
    if (row.rowId !== null && !rows.has(row.rowId)) rows.set(row.rowId, row);
  };
  for (const part of toTimelineParts(message)) {
    if (part.parentToolCallId) continue;
    if (part.kind === "data") add(dataRowClass(message, part, replies, steers));
    if (part.kind === "text" && part.text.trim() !== "") {
      add({
        rowId: `text:${part.id}`,
        class: "own-text",
        text: part.text,
        timestampMs: instantOf(part.timestamp),
      });
    }
  }
  return [...rows.values()];
}

export interface AgentMessages {
  index: AgentMessageIndex;
  /** The loaded messages in the form that the shared readers take. */
  sources: readonly AgentMessageSourceMessage[];
  replies: SessionMessageReplyIndex;
  steers: SteerProvenanceIndex;
}

/** The messages between agents of the loaded transcript, in the same model as the web app. */
export function agentMessagesOf(
  messages: readonly TranscriptMessage[],
  { atStart, running }: { atStart: boolean; running: boolean }
): AgentMessages {
  const loaded = messages.map(sourceOf);
  const replies = sessionMessageReplyIndex(loaded);
  const steers = steerProvenanceForMessages(loaded);
  const index = agentMessageIndex(loaded, {
    startLoaded: atStart,
    running,
    rowsOf: message => indexRows(message, replies, steers),
  });
  return { index, sources: loaded, replies, steers };
}

/** The rows of one message that a mark replaces, by row ID. Null hides a row behind another mark. */
export type MarkedRows = ReadonlyMap<string | null, MarkRow | null>;

const markedByIndex = new WeakMap<AgentMessageIndex, ReadonlyMap<string, MarkedRows>>();

/** What the marks replace in the transcript, by message ID. */
export function markedRows(index: AgentMessageIndex): ReadonlyMap<string, MarkedRows> {
  const known = markedByIndex.get(index);
  if (known) return known;
  const marked = new Map<string, Map<string | null, MarkRow | null>>();
  const put = (key: TranscriptRowKey, row: MarkRow | null) => {
    const place = parseTranscriptRowKey(key);
    if (!place) return;
    const rows = marked.get(place.messageId) ?? new Map<string | null, MarkRow | null>();
    marked.set(place.messageId, rows.set(place.rowId, row));
  };
  for (const key of index.hidden) put(key, null);
  for (const mark of index.marks) {
    const summary = summarizeAgentMessageMark(mark, index);
    const lastItemKey = mark.itemKeys.at(-1) ?? summary.firstItemKey;
    put(mark.anchor, { kind: "mark", key: `mark:${mark.anchor}`, summary, lastItemKey });
  }
  markedByIndex.set(index, marked);
  return marked;
}

/** The mark in the place of a part, null for a part behind a mark, or undefined for its own row. */
export function markOfPart(
  rows: MarkedRows | undefined,
  messageId: string,
  part: TranscriptMessagePart,
  position: number
): MarkRow | null | undefined {
  if (!rows) return undefined;
  const id = part.id ?? part.toolCallId ?? `${messageId}:${position}`;
  const sent = sessionSentMessagePart(part.type, part.data);
  return rows.get(sent ? `session-message:${sent.toolCallId || id}` : `data:${id}`);
}
