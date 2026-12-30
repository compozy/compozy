// The shared contract of the agent message index, the marks in the transcript and the messages drawer.
// `agent-message-index.ts` builds these values. The row classes and the item keys are in its header.

import type { SessionReplyOutcome } from "./session-message-payload";
import type { SessionReplyPeer } from "./session-message-replies";
import type { SteerProvenance } from "./steer-provenance";

export type AgentMessageVerb = "asks" | "answers" | "tells";

/** `answer` is text of this session that the daemon sent back to a waiting session. */
export type AgentMessageSource = "received" | "sent" | "reply" | "answer" | "steer";

/** The part of a thread message that the index reads. */
export interface AgentMessageSourceMessage {
  id: string;
  role?: string;
  content?: unknown;
  status?: unknown;
  /** The thread shape keeps the daemon's message metadata under `custom`. */
  metadata?: { custom?: unknown } | undefined;
}

/** One row of the transcript: thread message ID and row ID. Row IDs alone can repeat in a session. */
export type TranscriptRowKey = string & { readonly __brand: "TranscriptRowKey" };
export function transcriptRowKey(threadMessageId: string, rowId: string | null): TranscriptRowKey {
  return JSON.stringify([threadMessageId, rowId]) as TranscriptRowKey;
}

export interface ParsedTranscriptRowKey {
  messageId: string;
  rowId: string | null;
}

/** Parses the JSON tuple produced by `transcriptRowKey`. Returns `null` on malformed keys. */
export function parseTranscriptRowKey(row: TranscriptRowKey): ParsedTranscriptRowKey | null {
  try {
    const parsed: unknown = JSON.parse(row);
    if (!Array.isArray(parsed) || parsed.length !== 2) return null;
    const [messageId, rowId] = parsed;
    if (
      typeof messageId !== "string" ||
      messageId.length === 0 ||
      (typeof rowId !== "string" && rowId !== null)
    ) {
      return null;
    }
    return { messageId, rowId };
  } catch {
    return null;
  }
}

/** Identity of the steer receipt part that produced a `source: "steer"` item. */
export interface AgentMessageSteerReceiptRef {
  messageId: string | null;
  partId: string;
}

/** One session-origin steer receipt extracted from the transcript's derived data row. */
export interface AgentMessageSteerReceipt {
  partId: string;
  timestampMs: number | null;
  turnId: string | undefined;
  provenance: SteerProvenance;
}

/** Derived text and timestamp of one transcript text row (for answer items and agent moments). */
export interface AgentMessageDerivedText {
  text: string;
  timestampMs: number | null;
}

/** What the index needs to know about a row. The table in "Row classes" gives the class of each row. */
export type AgentMessageRow =
  | { rowId: string | null; class: "message"; receipts?: readonly AgentMessageSteerReceipt[] }
  | { rowId: string | null; class: "own-text"; text?: string; timestampMs?: number | null }
  | { rowId: string | null; class: "ends-mark" }
  | { rowId: string | null; class: "neutral" };

export interface AgentMessageItem {
  /** From the authored message ID, the peer and the direction. See "Item keys". */
  key: string;
  source: AgentMessageSource;
  /** `in`: the other side wrote it. `out`: this session wrote it. */
  direction: "in" | "out";
  verb: AgentMessageVerb;
  /** One peer, or several when one answer went to several sessions. */
  peers: readonly AgentMessagePeer[];
  timestampMs: number | null;
  row: TranscriptRowKey;
  /** Recorded questions, by item key. Empty when none is recorded or loaded. */
  answers: readonly string[];
  /** Null when nothing is recorded about a reply. */
  wait: "open" | SessionReplyOutcome | null;
  /** This reply or answer is not the last one for its question. */
  interim: boolean;
  /** The receiving agent is paused and has not answered. */
  held: boolean;
  send: "sending" | "sent" | "failed" | null;
  /** Steer receipt identity; non-null only when `source === "steer"`. */
  receipt: AgentMessageSteerReceiptRef | null;
}

export interface AgentMessagePeer extends SessionReplyPeer {
  workspaceId: string;
  agentName: string | null;
  titleAtSend: string | null;
}

/** A line of the main conversation. */
export interface AgentMessageMoment {
  row: TranscriptRowKey;
  writer: "operator" | "agent";
}

/** Derived text and timestamp for one assistant text row (answer item or agent moment). */
export interface AgentMessageDerivedText {
  text: string;
  timestampMs: number | null;
}

/** What the transcript draws. */
export interface AgentMessageMark {
  anchor: TranscriptRowKey;
  /** The messages behind the mark, one or more. The number counts them. */
  itemKeys: readonly string[];
}

/** What the drawer draws, in order. */
export interface AgentMessageSection {
  /** Null for the first section when no line of the conversation comes before it. */
  moment: AgentMessageMoment | null;
  /** Hidden messages, the opening message and the answers of this session. */
  items: readonly AgentMessageItem[];
}

export interface AgentMessageIndex {
  marks: readonly AgentMessageMark[];
  sections: readonly AgentMessageSection[];
  markByAnchor: ReadonlyMap<TranscriptRowKey, AgentMessageMark>;
  /** Rows that draw nothing. The anchor of a mark is not in this set. */
  hidden: ReadonlySet<TranscriptRowKey>;
  /** Absent for the opening message and for answers, because no mark hides them. */
  markOfItem: ReadonlyMap<string, AgentMessageMark>;
  itemByKey: ReadonlyMap<string, AgentMessageItem>;
  /** Derived text and timestamp for each answer item and agent moment row. */
  textByRow: ReadonlyMap<TranscriptRowKey, AgentMessageDerivedText>;
}

export interface AgentMessageIndexOptions {
  /** The first loaded message is the first message of the session. */
  startLoaded: boolean;
  /** The rows that the transcript draws for a message, in order. The transcript supplies it. */
  rowsOf: (message: AgentMessageSourceMessage) => readonly AgentMessageRow[];
  /** True when the session currently has an active turn in flight (before its first assistant part). */
  running?: boolean;
}
