import {
  flattenTranscriptEntries,
  isAgentEventPayload,
  toolCardDetails,
  transcriptStreamCursor,
  type ToolEntryRevision,
} from "@compozy/client-core";
import type { InfiniteData } from "@tanstack/react-query";

import { isProviderErrorEvent, isProviderFailureMarker } from "./provider-error";
import { isSpeechFailureEvent } from "./session-speech-failure";
import { partTurnId } from "./timeline-message-parts";

import type {
  NormalizedSessionTranscriptEntry,
  SessionMessage,
  SessionTranscriptPage,
} from "../types";

export type SessionTranscriptData = InfiniteData<SessionTranscriptPage, unknown>;

/** A reset replaces visible history even if retention expired the cursor in the same generation. */
export function hasLoadedTranscriptHistory(data: SessionTranscriptData | undefined): boolean {
  const head = transcriptStreamCursor(data);
  return head.generation !== undefined && (head.afterSequence ?? 0) > 0;
}

function isRecord(value: unknown): value is Record<string, unknown> {
  return typeof value === "object" && value !== null && !Array.isArray(value);
}

function compozyEventFromPart(part: unknown) {
  if (!isRecord(part) || part.type !== "data-compozy-event") {
    return null;
  }
  return isAgentEventPayload(part.data) ? part.data : null;
}

function eventTurnID(part: unknown, event: ReturnType<typeof compozyEventFromPart>): string | null {
  if (!event) return null;
  if (isRecord(part) && typeof part.turnId === "string" && part.turnId.trim() !== "") {
    return part.turnId;
  }
  if (isRecord(part) && typeof part.turn_id === "string" && part.turn_id.trim() !== "") {
    return part.turn_id;
  }
  return event.turn_id?.trim() || null;
}

interface ProviderFailurePart {
  index: number;
  turnID: string;
  kind: "marker" | "diagnostic" | "error";
  speechFailure: boolean;
}

const noFailureParts: readonly ProviderFailurePart[] = [];
const failurePartsByContent = new WeakMap<
  NonNullable<SessionMessage["parts"]>,
  readonly ProviderFailurePart[]
>();

function providerFailureParts(message: SessionMessage): readonly ProviderFailurePart[] {
  const parts = message.parts;
  if (!parts) return noFailureParts;
  const cached = failurePartsByContent.get(parts);
  if (cached) return cached;
  let failures: ProviderFailurePart[] | undefined;
  for (let index = 0; index < parts.length; index += 1) {
    const part = parts[index];
    const event = compozyEventFromPart(part);
    if (!event) continue;
    const speechFailure = isSpeechFailureEvent(event);
    const marker = isProviderFailureMarker(event) || (event.type !== "error" && speechFailure);
    if (!marker && event.type !== "error") continue;
    const turnID = eventTurnID(part, event);
    if (!turnID) continue;
    failures ??= [];
    failures.push({
      index,
      turnID,
      kind: marker ? "marker" : isProviderErrorEvent(event) ? "diagnostic" : "error",
      speechFailure,
    });
  }
  const result = failures ?? noFailureParts;
  failurePartsByContent.set(parts, result);
  return result;
}

/** Older reference pages only carried an entry sequence. Inline parts have no detail address. */
export function toolPartSequence(part: unknown, entrySequence: number) {
  if (!isRecord(part)) return undefined;
  const details = toolCardDetails(part.details);
  if (!details) return undefined;
  return details.updated_sequence ?? entrySequence;
}

// An unrelated text patch replaces the message but keeps this source part. Reuse
// its wrapper so the thread can also reuse the converted tool.
type SessionPart = NonNullable<SessionMessage["parts"]>[number];
const addressedParts = new WeakMap<
  SessionPart,
  SessionPart & { toolRevision: ToolEntryRevision }
>();
function addressToolPart(
  part: SessionPart,
  entryId: string,
  sequence: number,
  { epoch, generation }: SessionTranscriptPage
) {
  const cached = addressedParts.get(part);
  if (
    cached &&
    cached.toolRevision.entryId === entryId &&
    cached.toolRevision.sequence === sequence &&
    cached.toolRevision.epoch === epoch &&
    cached.toolRevision.generation === generation
  )
    return cached;
  const toolRevision = { entryId, epoch, generation, sequence };
  const next = Object.assign({}, part, { toolRevision });
  addressedParts.set(part, next);
  return next;
}

// Attach the part revision only to omitted tools. Unchanged entries keep their
// identity when a stream frame replaces the tail or an older page arrives.
const addressed = new WeakMap<
  NormalizedSessionTranscriptEntry,
  { epoch: number; generation: number; message: SessionMessage }
>();
function addressToolParts(
  entry: NormalizedSessionTranscriptEntry,
  head: SessionTranscriptPage | undefined
): SessionMessage {
  const { message } = entry;
  if (!head || !message.parts) return message;
  const { epoch, generation } = head;
  const previous = addressed.get(entry);
  if (previous?.epoch === epoch && previous.generation === generation) return previous.message;
  let parts: typeof message.parts | undefined;
  for (const [index, part] of message.parts.entries()) {
    if (!("details" in part)) continue;
    const sequence = toolPartSequence(part, entry.sequence);
    if (sequence === undefined) continue;
    parts ??= message.parts.slice();
    parts[index] = addressToolPart(part, message.id, sequence, head);
  }
  const next = parts ? { ...message, parts } : message;
  addressed.set(entry, { epoch, generation, message: next });
  return next;
}

/**
 * Collect failure turn IDs while extracting messages so ordinary updates
 * need only one pass. The daemon emits both a raw `error` event and a
 * `provider_failure` marker for the same turn, and the transcript shows one.
 * The marker wins by default; an `error` carrying an actionable provider
 * diagnostic (auth lapse, rate limit) wins instead because it names the
 * provider, the next step, and the occurrence context the marker lacks.
 */
export function projectTranscriptMessages(data: SessionTranscriptData | undefined): {
  messages: SessionMessage[];
  failedMessageIds: ReadonlySet<string>;
} {
  const entries = flattenTranscriptEntries(data);
  const messages: SessionMessage[] = [];
  let markerTurnIDs: Set<string> | undefined;
  let diagnosticTurnIDs: Set<string> | undefined;
  const failedTurnIDs = new Set<string>();
  const head = data?.pages[0];
  for (const entry of entries) {
    // Most history is one text part. Skip both caches when it needs no projection.
    const parts = entry.message.parts;
    const single = parts?.length === 1 ? parts[0] : undefined;
    if (single && single.type !== "data-compozy-event") {
      messages.push("details" in single ? addressToolParts(entry, head) : entry.message);
      continue;
    }
    const message = addressToolParts(entry, head);
    messages.push(message);
    for (const failure of providerFailureParts(message)) {
      if (failure.kind === "marker") (markerTurnIDs ??= new Set()).add(failure.turnID);
      else if (failure.kind === "diagnostic") (diagnosticTurnIDs ??= new Set()).add(failure.turnID);
      if (failure.speechFailure) failedTurnIDs.add(failure.turnID);
    }
  }
  // Resolve membership on the original messages: deduplication can remove
  // the very event that identified a partial response's failed turn.
  const failedMessageIds = failedSpeechMessages(messages, failedTurnIDs);
  if (!markerTurnIDs) return { messages, failedMessageIds };

  const projected: SessionMessage[] = [];
  for (const message of messages) {
    const parts = message.parts ?? [];
    if (parts.length === 0) continue;
    let hidden: Set<number> | undefined;
    for (const failure of providerFailureParts(message)) {
      if (
        markerTurnIDs.has(failure.turnID) &&
        (failure.kind === "error" ||
          (failure.kind === "marker" && diagnosticTurnIDs?.has(failure.turnID)))
      ) {
        hidden ??= new Set<number>();
        hidden.add(failure.index);
      }
    }
    if (!hidden) {
      projected.push(message);
      continue;
    }
    const visibleParts = parts.filter((_part, index) => !hidden.has(index));
    if (visibleParts.length === 0) continue;
    projected.push({ ...message, parts: visibleParts } as SessionMessage);
  }
  return { messages: projected, failedMessageIds };
}

const turnIDsByMessage = new WeakMap<SessionMessage, readonly string[]>();

function messageTurnIDs(message: SessionMessage): readonly string[] {
  const cached = turnIDsByMessage.get(message);
  if (cached) return cached;
  const ids = new Set<string>([message.id]);
  const add = (value: unknown) => {
    if (typeof value === "string" && value.trim()) ids.add(value.trim());
  };
  if (isRecord(message.metadata)) {
    add(message.metadata.turn_id);
    add(message.metadata.turnId);
  }
  for (const part of message.parts ?? []) {
    if (!isRecord(part)) continue;
    add(partTurnId(part, undefined));
  }
  const result = [...ids];
  turnIDsByMessage.set(message, result);
  return result;
}

function failedSpeechMessages(
  messages: readonly SessionMessage[],
  failedTurnIDs: ReadonlySet<string>
): ReadonlySet<string> {
  const ids = new Set<string>();
  if (failedTurnIDs.size === 0) return ids;
  for (const message of messages) {
    if (message.role === "assistant" && messageTurnIDs(message).some(id => failedTurnIDs.has(id))) {
      ids.add(message.id);
    }
  }
  return ids;
}

export function flattenTranscriptMessages(
  data: SessionTranscriptData | undefined
): SessionMessage[] {
  return projectTranscriptMessages(data).messages;
}
