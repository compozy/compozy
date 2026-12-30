import { toolMetadata } from "./message-part-metadata";
import { type Locale, getLocale } from "@compozy/i18n";
import {
  ExportedMessageRepository,
  type ThreadMessage,
  type ThreadMessageLike,
} from "@assistant-ui/react";

import type { SessionMessage } from "../types";
import { projectTranscriptMessages, type SessionTranscriptData } from "./session-transcript-query";
import { SESSION_MESSAGE_PART_NAME } from "./session-message-payload";
import { createThreadPartCache, type ThreadPartContext } from "./thread-part-cache";
import { toolPartResult } from "./tool-part-error";

type SessionMessagePart = NonNullable<SessionMessage["parts"]>[number];
type ThreadContentPart = Exclude<ThreadMessageLike["content"], string>[number];
type SessionMessageWithStatus = SessionMessage & { status?: ThreadMessageLike["status"] };
type ExportedThreadMessageItem = { message: ThreadMessage };
type JSONValue = null | string | number | boolean | readonly JSONValue[] | JSONObject;
type JSONObject = { readonly [key: string]: JSONValue };

/** A conversion and the language of the texts in it. */
interface LocalizedConversion<Converted> {
  converted: Converted;
  locale: Locale;
}

const threadMessageBySource = new WeakMap<SessionMessage, LocalizedConversion<ThreadMessage>>();

interface ThreadMessageSequenceCacheNode {
  children: WeakMap<ThreadMessage, ThreadMessageSequenceCacheNode>;
  result?: WeakRef<ThreadMessage[]>;
}

const emptyThreadMessages: ThreadMessage[] = [];
const sequencesByTail = new WeakMap<
  ThreadMessage,
  WeakRef<ThreadMessage[]> | ThreadMessageSequenceCacheNode
>();

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

function stringField(record: Record<string, unknown>, key: string): string | undefined {
  const value = record[key];
  return typeof value === "string" ? value : undefined;
}

function isJSONValue(value: unknown, depth: number = 0): value is JSONValue {
  if (depth > 100) {
    return false;
  }

  if (value === null || typeof value === "string" || typeof value === "boolean") {
    return true;
  }

  if (typeof value === "number") {
    return Number.isFinite(value);
  }

  if (Array.isArray(value)) {
    return value.every(item => isJSONValue(item, depth + 1));
  }

  if (isRecord(value)) {
    return Object.values(value).every(item => isJSONValue(item, depth + 1));
  }

  return false;
}

function toJSONObject(value: unknown): JSONObject {
  if (!isRecord(value)) {
    return {};
  }
  return isJSONValue(value) ? value : {};
}

// `partIndex` is the part's position in the daemon's projected `message.parts`:
// the identity search results (`part_index`) name, carried through the runtime
// so a row can tell it holds the matched part.
function threadPartMetadata(
  record: Record<string, unknown>,
  partIndex?: number
): Record<string, string> {
  const metadata: Record<string, string> = {};
  if (partIndex !== undefined) {
    metadata.partIndex = String(partIndex);
  }
  const turnId = stringField(record, "turn_id") ?? stringField(record, "turnId");
  if (turnId) {
    metadata.turnId = turnId;
  }
  const timestamp = stringField(record, "timestamp");
  if (timestamp) {
    metadata.timestamp = timestamp;
  }
  const state = stringField(record, "state");
  if (state) {
    metadata.state = state;
  }
  // Provider-native attribution (S8): the subagent card owns this part.
  const parentToolCallId = stringField(record, "parentToolCallId");
  if (parentToolCallId) {
    metadata.parentToolCallId = parentToolCallId;
  }
  return metadata;
}

/** Retains provider identity and title when adapting a persisted tool call for the thread. */
function toToolPart(
  record: Record<string, unknown>,
  type: string,
  { locale, partIndex }: ThreadPartContext
): ThreadContentPart {
  const toolName =
    (type === "dynamic-tool" ? "" : type.slice("tool-".length).trim()) ||
    stringField(record, "toolName") ||
    "tool";
  const toolCallId =
    stringField(record, "toolCallId") || stringField(record, "tool_call_id") || `${toolName}-call`;
  const input = record.input;
  const state = stringField(record, "state");
  const isError = state === "output-error" || Boolean(record.isError);

  return {
    type: "tool-call" as const,
    ...toolMetadata(record),
    toolCallId,
    toolName,
    toolTitle: stringField(record, "title"),
    args: toJSONObject(input),
    // No surface reads the text form. Without one, assistant-ui serializes the complete input.
    argsText: "",
    result: toolPartResult(record, isError, locale),
    isError,
    ...threadPartMetadata(record, partIndex),
  } as ThreadContentPart;
}

const TRANSCRIPT_MARKER_EVENT_PREFIX = "transcript_marker.";

/**
 * The daemon's persisted marker events carry the marker under `raw`
 * (`{kind, occurred_at, summary, evidence}`) while live-streamed ones may carry
 * `marker`; every consumer reads `marker`, so the boundary sets it once from
 * `raw` and keeps `raw` untouched.
 */
function normalizeCompozyEvent(data: unknown): unknown {
  if (!isRecord(data) || isRecord(data.marker)) return data;
  const type = stringField(data, "type") ?? "";
  const raw = data.raw;
  if (!type.startsWith(TRANSCRIPT_MARKER_EVENT_PREFIX) || !isRecord(raw)) return data;
  const kind = stringField(raw, "kind");
  if (!kind) return data;
  return {
    ...data,
    marker: {
      kind,
      summary: stringField(raw, "summary") ?? stringField(data, "text") ?? "",
      occurred_at: stringField(raw, "occurred_at") ?? stringField(data, "timestamp") ?? "",
      ...(isRecord(raw.evidence) ? { evidence: raw.evidence } : {}),
      ...(raw.diagnostic !== undefined ? { diagnostic: raw.diagnostic } : {}),
    },
  };
}

interface MessageBoundaryFacts {
  turnId?: string;
  /** Earliest `tool_call` event time per tool call id, from the message's own events. */
  toolCallTimes: ReadonlyMap<string, string>;
}

// Tool parts carry no time of their own; the daemon's `tool_call` events in the
// same message do, keyed by the call id. Text and tool parts also carry no
// turn id; the message's turn (from its events or its metadata) is theirs.
function messageBoundaryFacts(message: SessionMessage): MessageBoundaryFacts {
  const toolCallTimes = new Map<string, string>();
  let turnId: string | undefined;
  for (const part of message.parts ?? []) {
    if (!isRecord(part)) continue;
    const type = stringField(part, "type") ?? "";
    if (!type.startsWith("data-")) continue;
    const data = (part as { data?: unknown }).data;
    if (!isRecord(data)) continue;
    turnId ??= stringField(data, "turn_id");
    const toolCallId = stringField(data, "tool_call_id");
    const timestamp = stringField(data, "timestamp");
    if (data.type === "tool_call" && toolCallId && timestamp && !toolCallTimes.has(toolCallId)) {
      toolCallTimes.set(toolCallId, timestamp);
    }
  }
  return {
    turnId:
      turnId ?? (isRecord(message.metadata) ? stringField(message.metadata, "turn_id") : undefined),
    toolCallTimes,
  };
}

function withBoundaryFacts(
  part: Record<string, unknown>,
  type: string,
  { toolCalledAt, turnId }: ThreadPartContext
): Record<string, unknown> {
  let next = part;
  if (turnId && !stringField(part, "turn_id") && !stringField(part, "turnId")) {
    next = { ...next, turnId };
  }
  const isTool = type.startsWith("tool-") || type === "dynamic-tool";
  if (isTool && toolCalledAt && !stringField(part, "timestamp")) {
    next = { ...next, timestamp: toolCalledAt };
  }
  return next;
}

function toThreadPart(
  sourcePart: Record<string, unknown>,
  context: ThreadPartContext
): ThreadContentPart | null {
  const type = stringField(sourcePart, "type");
  if (!type) {
    return null;
  }
  const { partIndex } = context;
  const part = withBoundaryFacts(sourcePart, type, context);

  if (type === "text") {
    return {
      type: "text" as const,
      text: stringField(part, "text") ?? "",
      ...threadPartMetadata(part, partIndex),
    } as ThreadContentPart;
  }

  if (type === "reasoning") {
    return {
      type: "reasoning" as const,
      text: stringField(part, "text") ?? "",
      ...threadPartMetadata(part, partIndex),
    } as ThreadContentPart;
  }

  if (type.startsWith("data-")) {
    const data = (part as { data?: unknown }).data;
    // assistant-ui rebuilds data-* shorthand with only name, data and id. A send needs
    // the same turnId as its tool call even when a queued prompt split the turn.
    if (type === SESSION_MESSAGE_PART_NAME) {
      return {
        type: "data",
        name: type.slice("data-".length),
        data,
        ...threadPartMetadata(part, partIndex),
      };
    }
    return {
      type: type as `data-${string}`,
      data: type === "data-compozy-event" ? normalizeCompozyEvent(data) : data,
      ...threadPartMetadata(part, partIndex),
    } as ThreadContentPart;
  }

  if (type.startsWith("tool-") || type === "dynamic-tool") {
    return toToolPart(part, type, context);
  }

  if (type === "file") {
    const url = stringField(part, "url") ?? stringField(part, "data");
    const mimeType = stringField(part, "mediaType") ?? stringField(part, "mimeType");
    const filename = stringField(part, "filename");
    if (!url || !mimeType) {
      return null;
    }
    return {
      type: "file" as const,
      data: url,
      mimeType,
      ...(filename ? { filename } : {}),
      ...threadPartMetadata(part),
    } as ThreadContentPart;
  }

  return null;
}

const cachedThreadPart = createThreadPartCache(toThreadPart);

function threadPartOf(
  sourcePart: SessionMessagePart,
  partIndex: number,
  facts: MessageBoundaryFacts,
  locale: Locale
): ThreadContentPart | null {
  if (!isRecord(sourcePart)) {
    return null;
  }
  return cachedThreadPart(sourcePart, {
    locale,
    partIndex,
    toolCalledAt: facts.toolCallTimes.get(stringField(sourcePart, "toolCallId") ?? ""),
    turnId: facts.turnId,
  });
}

// assistant-ui accepts a `system` message only as exactly one text part. Any other
// system projection (the compaction item's data part) is carried as an assistant
// message — the role whose parts the timeline renders — instead of failing the
// whole thread conversion.
function toThreadRole(
  role: SessionMessage["role"],
  parts: readonly ThreadContentPart[]
): ThreadMessageLike["role"] {
  if (role === "system") {
    return parts.length === 1 && parts[0]?.type === "text" ? "system" : "assistant";
  }
  if (role === "user" || role === "assistant") {
    return role;
  }
  return "assistant";
}

function toThreadMetadata(message: SessionMessage): ThreadMessageLike["metadata"] | undefined {
  if (!isRecord(message.metadata)) {
    return undefined;
  }
  return { custom: message.metadata };
}

export function toThreadMessageLikes(
  messages: SessionMessage[],
  locale: Locale = getLocale()
): ThreadMessageLike[] {
  return messages.map(message => {
    const facts = messageBoundaryFacts(message);
    const parts =
      message.parts
        ?.map((part, index) => threadPartOf(part, index, facts, locale))
        .filter(part => part !== null) ?? [];
    const role = toThreadRole(message.role, parts);
    const status = role === "assistant" ? (message as SessionMessageWithStatus).status : undefined;
    const metadata = toThreadMetadata(message);
    return {
      id: message.id,
      role,
      content: parts,
      status,
      metadata,
    } satisfies ThreadMessageLike;
  });
}

function toReadonlyThreadMessage(message: SessionMessage, locale: Locale): ThreadMessage {
  const cached = threadMessageBySource.get(message);
  if (cached?.locale === locale) return cached.converted;

  const repository: { messages: ExportedThreadMessageItem[] } = ExportedMessageRepository.fromArray(
    toThreadMessageLikes([message], locale)
  );
  const converted = repository.messages[0]?.message;
  if (!converted) {
    throw new Error(`Failed to convert transcript message "${message.id}"`);
  }
  threadMessageBySource.set(message, { converted, locale });
  return converted;
}

function shareSequence(
  root: ThreadMessageSequenceCacheNode,
  messages: ThreadMessage[]
): ThreadMessage[] {
  let node = root;
  for (let index = 0; index < messages.length - 1; index++) {
    const message = messages[index]!;
    let child = node.children.get(message);
    if (!child) {
      child = { children: new WeakMap() };
      node.children.set(message, child);
    }
    node = child;
  }

  const cached = node.result?.deref();
  if (cached) return cached;

  node.result = new WeakRef(messages);
  return messages;
}

const failedThreadMessageBySource = new WeakMap<ThreadMessage, ThreadMessage>();

function withSpeechFailure(message: ThreadMessage): ThreadMessage {
  if (message.role !== "assistant") return message;
  const cached = failedThreadMessageBySource.get(message);
  if (cached) return cached;
  // Keep the displayed status and error marker unchanged. Only speech needs
  // the classification that the canonical transcript's deduplication hid.
  const failed: ThreadMessage = {
    ...message,
    metadata: {
      ...message.metadata,
      custom: { ...message.metadata.custom, speechFailedTurn: true },
    },
  };
  failedThreadMessageBySource.set(message, failed);
  return failed;
}

export function toReadonlyThreadMessages(
  messages: SessionMessage[],
  locale: Locale = getLocale(),
  failedMessageIds?: ReadonlySet<string>
): ThreadMessage[] {
  if (messages.length === 0) return emptyThreadMessages;

  // A streaming replacement has a new tail, so it cannot match any held view.
  // Only index prefixes when different histories actually share that tail.
  const result = messages.map(item => {
    const message = toReadonlyThreadMessage(item, locale);
    return failedMessageIds?.has(message.id) ? withSpeechFailure(message) : message;
  });
  const tail = result[result.length - 1]!;
  const known = sequencesByTail.get(tail);
  if (known && "children" in known) return shareSequence(known, result);
  const held = known?.deref();
  if (held) {
    if (held.length === result.length && held.every((row, index) => row === result[index])) {
      return held;
    }
    const root = { children: new WeakMap<ThreadMessage, ThreadMessageSequenceCacheNode>() };
    sequencesByTail.set(tail, root);
    shareSequence(root, held);
    return shareSequence(root, result);
  }
  // Loaded rows must not retain every previous array as the stream grows.
  sequencesByTail.set(tail, new WeakRef(result));
  return result;
}

// TanStack Query replaces the data object on a transcript change. Scope the
// complete projection to that exact value so unrelated renders skip both walks.
const threadByTranscript = new WeakMap<
  SessionTranscriptData,
  LocalizedConversion<ThreadMessage[]>
>();

export function threadMessagesForTranscript(
  data: SessionTranscriptData | undefined,
  locale: Locale = getLocale()
): ThreadMessage[] {
  if (!data) return emptyThreadMessages;
  const cached = threadByTranscript.get(data);
  if (cached?.locale === locale) return cached.converted;
  const { messages, failedMessageIds } = projectTranscriptMessages(data);
  const converted = toReadonlyThreadMessages(messages, locale, failedMessageIds);
  threadByTranscript.set(data, { converted, locale });
  return converted;
}
