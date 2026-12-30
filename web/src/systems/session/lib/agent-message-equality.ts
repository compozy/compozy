// Structural equality, tail-delta checks, and index-referenced source projection so streaming
// prose deltas skip full-thread rebuilds and keep stable identities for transcript and drawer.

import type { MessageIndexFacts } from "./agent-message-facts";
import {
  parseTranscriptRowKey,
  type AgentMessageIndex,
  type AgentMessageItem,
  type AgentMessageMark,
  type AgentMessageMoment,
  type AgentMessagePeer,
  type AgentMessageRow,
  type AgentMessageSection,
  type AgentMessageSourceMessage,
} from "./agent-message-types";
import { deriveTurnOutcomes, type SessionTurnOutcomes } from "./session-turn-outcomes";

function sameStrings(left: readonly string[], right: readonly string[]): boolean {
  return left.length === right.length && left.every((value, index) => value === right[index]);
}

function sameStringSet(left: ReadonlySet<string>, right: ReadonlySet<string>): boolean {
  if (left.size !== right.size) return false;
  for (const value of left) {
    if (!right.has(value)) return false;
  }
  return true;
}

function sameTurnOutcomes(left: SessionTurnOutcomes, right: SessionTurnOutcomes): boolean {
  if (left.size !== right.size) return false;
  for (const [key, value] of left) {
    if (right.get(key) !== value) return false;
  }
  return true;
}

function samePeer(left: AgentMessagePeer, right: AgentMessagePeer): boolean {
  return (
    left.sessionId === right.sessionId &&
    left.workspaceId === right.workspaceId &&
    left.agentName === right.agentName &&
    left.titleAtSend === right.titleAtSend &&
    left.computerId === right.computerId &&
    left.computerName === right.computerName
  );
}

function sameReceipt(
  left: AgentMessageItem["receipt"],
  right: AgentMessageItem["receipt"]
): boolean {
  if (left === right) return true;
  if (!left || !right) return false;
  return left.messageId === right.messageId && left.partId === right.partId;
}

function sameItem(left: AgentMessageItem, right: AgentMessageItem): boolean {
  return (
    left.key === right.key &&
    left.source === right.source &&
    left.direction === right.direction &&
    left.verb === right.verb &&
    left.timestampMs === right.timestampMs &&
    left.row === right.row &&
    left.wait === right.wait &&
    left.interim === right.interim &&
    left.held === right.held &&
    left.send === right.send &&
    sameReceipt(left.receipt, right.receipt) &&
    sameStrings(left.answers, right.answers) &&
    left.peers.length === right.peers.length &&
    left.peers.every((peer, index) => samePeer(peer, right.peers[index]!))
  );
}

function sameMoment(left: AgentMessageMoment | null, right: AgentMessageMoment | null): boolean {
  if (left === right) return true;
  if (!left || !right) return false;
  return left.row === right.row && left.writer === right.writer;
}

function sameMark(left: AgentMessageMark, right: AgentMessageMark): boolean {
  return left.anchor === right.anchor && sameStrings(left.itemKeys, right.itemKeys);
}

function sameSection(left: AgentMessageSection, right: AgentMessageSection): boolean {
  return (
    sameMoment(left.moment, right.moment) &&
    left.items.length === right.items.length &&
    left.items.every((item, index) => sameItem(item, right.items[index]!))
  );
}

/** Two indexes describe the exact same marks, hidden rows, sections and items. */
export function sameAgentMessageIndex(held: AgentMessageIndex, next: AgentMessageIndex): boolean {
  return (
    held.marks.length === next.marks.length &&
    held.hidden.size === next.hidden.size &&
    held.sections.length === next.sections.length &&
    held.marks.every((mark, index) => sameMark(mark, next.marks[index]!)) &&
    [...next.hidden].every(row => held.hidden.has(row)) &&
    held.sections.every((section, index) => sameSection(section, next.sections[index]!))
  );
}

/** True when two classified row arrays have identical row IDs and classes with no steer receipts. */
export function samePlainRows(
  left: readonly AgentMessageRow[],
  right: readonly AgentMessageRow[]
): boolean {
  if (left.length !== right.length) return false;
  for (let index = 0; index < left.length; index += 1) {
    const a = left[index]!;
    const b = right[index]!;
    if (a.rowId !== b.rowId || a.class !== b.class) return false;
    if (a.class === "message" || b.class === "message") return false;
  }
  return true;
}

/** True when every prefix message `[0..length-2]` is object-identical across two thread lists. */
export function hasIdenticalPrefix(
  previous: readonly AgentMessageSourceMessage[],
  next: readonly AgentMessageSourceMessage[]
): boolean {
  if (previous.length !== next.length || next.length < 2) return false;
  for (let index = 0; index < next.length - 1; index += 1) {
    if (previous[index] !== next[index]) return false;
  }
  return true;
}

/**
 * True when an assistant tail replacement only streamed ordinary text/reasoning/tool deltas
 * without changing any agent-message fact, turn-running state, turn outcome, or row class.
 */
export function isPlainAssistantTailDelta(
  prevTail: AgentMessageSourceMessage,
  nextTail: AgentMessageSourceMessage,
  prevFacts: MessageIndexFacts,
  nextFacts: MessageIndexFacts,
  prevRows: readonly AgentMessageRow[],
  nextRows: readonly AgentMessageRow[]
): boolean {
  if (prevTail.role !== "assistant" || nextTail.role !== "assistant") return false;
  if (
    prevFacts.sentReplies.length > 0 ||
    nextFacts.sentReplies.length > 0 ||
    prevFacts.sentByRowId.size > 0 ||
    nextFacts.sentByRowId.size > 0 ||
    prevFacts.steerByRowId.size > 0 ||
    nextFacts.steerByRowId.size > 0 ||
    prevFacts.reply !== null ||
    nextFacts.reply !== null
  ) {
    return false;
  }
  if (
    prevFacts.statusRunning !== nextFacts.statusRunning ||
    !sameStringSet(prevFacts.turnIds, nextFacts.turnIds) ||
    !sameStringSet(prevFacts.liveTextOrReasoningTurns, nextFacts.liveTextOrReasoningTurns) ||
    !sameStringSet(prevFacts.runningToolTurns, nextFacts.runningToolTurns)
  ) {
    return false;
  }
  if (!samePlainRows(prevRows, nextRows)) return false;
  return sameTurnOutcomes(deriveTurnOutcomes([prevTail]), deriveTurnOutcomes([nextTail]));
}

const referencedIdsByIndex = new WeakMap<AgentMessageIndex, ReadonlySet<string>>();

function referencedMessageIds(index: AgentMessageIndex): ReadonlySet<string> {
  const cached = referencedIdsByIndex.get(index);
  if (cached) return cached;
  const ids = new Set<string>();
  for (const item of index.itemByKey.values()) {
    const parsed = parseTranscriptRowKey(item.row);
    if (parsed) ids.add(parsed.messageId);
  }
  for (const section of index.sections) {
    if (!section.moment) continue;
    const parsed = parseTranscriptRowKey(section.moment.row);
    if (parsed) ids.add(parsed.messageId);
  }
  referencedIdsByIndex.set(index, ids);
  return ids;
}

/**
 * Projects only the thread messages that `index` refers to (items and moments), returning
 * `previous` unchanged when every referenced message keeps its object identity across stream deltas.
 */
export function agentMessageSourcesById(
  messages: readonly AgentMessageSourceMessage[],
  index: AgentMessageIndex,
  previous?: ReadonlyMap<string, AgentMessageSourceMessage>
): ReadonlyMap<string, AgentMessageSourceMessage> {
  const ids = referencedMessageIds(index);
  if (ids.size === 0) {
    return previous && previous.size === 0 ? previous : new Map();
  }

  if (previous && previous.size === ids.size) {
    let matched = 0;
    let unchanged = true;
    for (const message of messages) {
      if (!ids.has(message.id)) continue;
      if (previous.get(message.id) !== message) {
        unchanged = false;
        break;
      }
      matched += 1;
    }
    if (unchanged && matched === previous.size) return previous;
  }

  const next = new Map<string, AgentMessageSourceMessage>();
  for (const message of messages) {
    if (ids.has(message.id)) next.set(message.id, message);
  }
  if (previous && previous.size === next.size) {
    let unchanged = true;
    for (const [id, message] of next) {
      if (previous.get(id) !== message) {
        unchanged = false;
        break;
      }
    }
    if (unchanged) return previous;
  }
  return next;
}
