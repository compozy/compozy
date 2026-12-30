import { isDeliberateTerminalTool } from "./session-terminal-tools";
import { SESSION_MESSAGE_PART_NAME, sessionSentMessagePart } from "./session-message-payload";
import { isRecord } from "./timeline-message-parts";
import type { NormalizedSessionTranscriptEntry, SessionTranscriptSearchMatch } from "../types";
import type { SessionSequenceRange } from "./session-navigation";
import { createThreadStableValue, sameEntries } from "./thread-stable-value";

/*
 * The loaded transcript as navigation sees it: entries by start sequence, the
 * row each lands on, and — for a search match — the exact part and field the
 * daemon matched, read from the loaded entry's projected parts.
 */

/** One loaded entry: its start cursor, row identity, turn, parts and time. */
export interface SessionSequenceEntry {
  sequence: number;
  messageId: string;
  role: string;
  /** The turn the parts name; the message id when none does (the timeline's own fallback). */
  turnId: string;
  /** The canonical projected parts, in the daemon's order (`part_index` indexes into them). */
  parts: readonly unknown[];
  /** Message metadata as projected by the daemon (origin, synthetic wake, etc.). */
  metadata?: unknown;
  /** Epoch milliseconds of the earliest timestamped part, when any part carries one. */
  at: number | null;
}

export interface SessionSequenceIndex {
  /** Ascending by start sequence. */
  entries: readonly SessionSequenceEntry[];
  range: SessionSequenceRange | null;
  bySequence: ReadonlyMap<number, SessionSequenceEntry>;
  sequenceOfMessage: ReadonlyMap<string, number>;
}

const EMPTY_SEQUENCE_INDEX: SessionSequenceIndex = {
  bySequence: new Map(),
  entries: [],
  range: null,
  sequenceOfMessage: new Map(),
};

function readString(record: unknown, key: string): string | undefined {
  if (typeof record !== "object" || record === null) return undefined;
  const value = (record as Record<string, unknown>)[key];
  return typeof value === "string" && value.length > 0 ? value : undefined;
}

function partTurnId(parts: readonly unknown[]): string | undefined {
  for (const part of parts) {
    const turnId = readString(part, "turn_id") ?? readString(part, "turnId");
    if (turnId) return turnId;
  }
  return undefined;
}

function partsEarliestAt(parts: readonly unknown[]): number | null {
  let earliest: number | null = null;
  for (const part of parts) {
    const stamp = readString(part, "timestamp");
    if (!stamp) continue;
    const ms = Date.parse(stamp);
    if (!Number.isFinite(ms)) continue;
    if (earliest === null || ms < earliest) earliest = ms;
  }
  return earliest;
}

interface PartsSequenceMeta {
  at: number | null;
  turnId: string | undefined;
}

const sequenceMetaByParts = new WeakMap<readonly unknown[], PartsSequenceMeta>();
const sequenceIndexByEntries = new WeakMap<
  readonly NormalizedSessionTranscriptEntry[],
  SessionSequenceIndex
>();

function sequenceMetaForParts(parts: readonly unknown[]): PartsSequenceMeta {
  const cached = sequenceMetaByParts.get(parts);
  if (cached) return cached;
  const meta: PartsSequenceMeta = {
    at: partsEarliestAt(parts),
    turnId: partTurnId(parts),
  };
  sequenceMetaByParts.set(parts, meta);
  return meta;
}

/**
 * The loaded transcript pages as a sequence index. Pure over the cache data;
 * cached per immutable entries array and per entry parts array so scroll/resize
 * renders and single-chunk updates avoid rescanning historical timestamps.
 */
export function indexTranscriptSequences(
  entries: readonly NormalizedSessionTranscriptEntry[]
): SessionSequenceIndex {
  if (entries.length === 0) return EMPTY_SEQUENCE_INDEX;
  const cached = sequenceIndexByEntries.get(entries);
  if (cached) return cached;
  const bySequence = new Map<number, SessionSequenceEntry>();
  const sequenceOfMessage = new Map<string, number>();
  const indexed: SessionSequenceEntry[] = [];
  for (const entry of entries) {
    const parts: readonly unknown[] = entry.message.parts ?? [];
    const meta = sequenceMetaForParts(parts);
    const item: SessionSequenceEntry = {
      at: meta.at,
      messageId: entry.message.id,
      metadata: entry.message.metadata,
      parts,
      role: entry.message.role,
      sequence: entry.start_sequence,
      turnId: meta.turnId ?? entry.message.id,
    };
    indexed.push(item);
    bySequence.set(item.sequence, item);
    sequenceOfMessage.set(item.messageId, item.sequence);
  }
  indexed.sort((a, b) => a.sequence - b.sequence);
  const index: SessionSequenceIndex = {
    bySequence,
    entries: indexed,
    range: { from: indexed[0]!.sequence, to: indexed[indexed.length - 1]!.sequence },
    sequenceOfMessage,
  };
  sequenceIndexByEntries.set(entries, index);
  return index;
}

export type SessionFindMatchPartKind = "text" | "reasoning" | "tool" | "data" | "file" | "other";

/** Where a search match lives in the loaded entry, as the daemon reported it. */
export interface SessionFindMatchSource {
  partIndex: number;
  /** `text | title | tool_name | filename | error | input | output` as the daemon names them. */
  field: string;
  kind: SessionFindMatchPartKind;
  toolCallId: string | null;
  /** The part rests behind the turn's settled fold (reasoning and transient tool work). */
  insideFold: boolean;
  /** Seeing the matched field needs the part's collapsed body open (reasoning, tool input/output/error). */
  opensBody: boolean;
}

function partKind(type: string): SessionFindMatchPartKind {
  if (type === "text") return "text";
  if (type === "reasoning") return "reasoning";
  if (type === "dynamic-tool" || type.startsWith("tool-")) return "tool";
  if (type === "data" || type.startsWith("data-")) return "data";
  if (type === "file") return "file";
  return "other";
}

function isOwnedSessionMessageTool(
  entry: SessionSequenceEntry,
  part: unknown,
  toolCallId: string | null
): boolean {
  if (!toolCallId || !isRecord(part) || readString(part, "parentToolCallId")) return false;
  for (const candidate of entry.parts) {
    if (!isRecord(candidate)) continue;
    const type = readString(candidate, "type");
    const isData =
      type === SESSION_MESSAGE_PART_NAME ||
      (type === "data" && readString(candidate, "name") === "compozy-session-message");
    if (!isData) continue;
    if (
      sessionSentMessagePart(SESSION_MESSAGE_PART_NAME, candidate.data)?.toolCallId === toolCallId
    )
      return true;
  }
  return false;
}

/**
 * The matched part and field, located in the loaded entry from the daemon's
 * `part_index`/`field`. `null` when the match carries no source (an older
 * daemon) or the index names no loaded part — callers then know nothing about
 * the part and must not claim one.
 */
export function findMatchSource(
  match: Pick<SessionTranscriptSearchMatch, "part_index" | "field">,
  entry: SessionSequenceEntry | undefined
): SessionFindMatchSource | null {
  const partIndex = match.part_index;
  if (!entry || partIndex === undefined || partIndex === null || partIndex < 0) return null;
  const part = entry.parts[partIndex];
  if (part === undefined) return null;
  const kind = partKind(readString(part, "type") ?? "");
  const field = match.field ?? "";
  const toolName =
    kind === "tool"
      ? (readString(part, "toolName") ?? (readString(part, "type") ?? "").slice("tool-".length))
      : "";
  const toolCallId = kind === "tool" ? (readString(part, "toolCallId") ?? null) : null;
  // A `compozy__session_prompt` call paired with a `data-compozy-session-message` part draws as a
  // `session-message` row (or hides behind a mark), never inside a settled turn fold.
  const ownedSessionMessage = kind === "tool" && isOwnedSessionMessageTool(entry, part, toolCallId);
  return {
    field,
    insideFold:
      entry.role === "assistant" &&
      (kind === "reasoning" ||
        (kind === "tool" && !ownedSessionMessage && !isDeliberateTerminalTool(toolName))),
    kind,
    opensBody:
      kind === "reasoning" ||
      (kind === "tool" &&
        !ownedSessionMessage &&
        (field === "input" ||
          field === "output" ||
          field === "error" ||
          field === "title" ||
          field === "tool_name")),
    partIndex,
    toolCallId,
  };
}

const NO_FOLD_MATCHES: ReadonlyMap<string, number> = new Map();
const stableFoldMatches = createThreadStableValue<ReadonlyMap<string, number>>(sameEntries);

/**
 * Matches behind each turn's fold, by the daemon's `turn_id`, over the loaded entries. A stream
 * delta that changes no count returns the same map, so the rows that read it stay asleep.
 */
export function findMatchesInsideFolds(
  matches: readonly SessionTranscriptSearchMatch[],
  index: SessionSequenceIndex
): ReadonlyMap<string, number> {
  const counts = new Map<string, number>();
  for (const match of matches) {
    const source = findMatchSource(match, index.bySequence.get(match.sequence));
    if (!source?.insideFold) continue;
    counts.set(match.turn_id, (counts.get(match.turn_id) ?? 0) + 1);
  }
  return counts.size === 0 ? NO_FOLD_MATCHES : stableFoldMatches(matches, counts);
}

/**
 * The row a jump lands on: the entry that starts at `sequence`, or the nearest
 * loaded entry above it when the cursor names none (the thread renders one row
 * per entry, whatever its role).
 */
export function landingMessageId(index: SessionSequenceIndex, sequence: number): string | null {
  let landing: string | null = null;
  for (const entry of index.entries) {
    if (entry.sequence > sequence) break;
    landing = entry.messageId;
  }
  return landing;
}

/** The trail's reading inputs from the first/last rows in view, as sequences. */
export function visibleSequenceWindow(
  index: SessionSequenceIndex,
  firstVisibleMessageId: string | null,
  lastVisibleMessageId: string | null
): { top: number | null; range: SessionSequenceRange | null } {
  const top =
    firstVisibleMessageId === null
      ? null
      : (index.sequenceOfMessage.get(firstVisibleMessageId) ?? null);
  const bottom =
    lastVisibleMessageId === null
      ? null
      : (index.sequenceOfMessage.get(lastVisibleMessageId) ?? null);
  if (top === null) return { range: null, top: null };
  return { range: { from: top, to: bottom ?? top }, top };
}
