// Structural equality, shared tail-delta guard, and index-referenced source projection so
// streaming prose deltas (plain or after an unchanged send) skip full-thread rebuilds and keep
// stable identities for the transcript and drawer.

import {
  messageIndexFacts,
  type MessageIndexFacts,
  type SentPartFact,
  type TextPartSnapshot,
} from "./agent-message-facts";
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

function sameTextByRow(
  left: AgentMessageIndex["textByRow"],
  right: AgentMessageIndex["textByRow"]
): boolean {
  if (left.size !== right.size) return false;
  for (const [key, entry] of left) {
    const other = right.get(key);
    if (!other || other.text !== entry.text || other.timestampMs !== entry.timestampMs) {
      return false;
    }
  }
  return true;
}

/** Two indexes describe the exact same marks, hidden rows, sections, items, and derived text. */
export function sameAgentMessageIndex(held: AgentMessageIndex, next: AgentMessageIndex): boolean {
  return (
    held.startLoaded === next.startLoaded &&
    held.marks.length === next.marks.length &&
    held.hidden.size === next.hidden.size &&
    held.sections.length === next.sections.length &&
    sameTextByRow(held.textByRow, next.textByRow) &&
    held.marks.every((mark, index) => sameMark(mark, next.marks[index]!)) &&
    [...next.hidden].every(row => held.hidden.has(row)) &&
    held.sections.every((section, index) => sameSection(section, next.sections[index]!))
  );
}

function sameSentFact(left: SentPartFact, right: SentPartFact): boolean {
  return (
    left.sendKey === right.sendKey &&
    left.turnId === right.turnId &&
    left.state === right.state &&
    left.requestedReply === right.requestedReply &&
    left.timestampMs === right.timestampMs &&
    left.bodyText === right.bodyText &&
    left.errorText === right.errorText &&
    left.part.targetComputer === right.part.targetComputer &&
    left.part.targetComputerId === right.part.targetComputerId &&
    left.part.targetComputerName === right.part.targetComputerName &&
    left.part.targetSessionId === right.part.targetSessionId &&
    left.part.targetWorkspaceId === right.part.targetWorkspaceId &&
    left.part.toolCallId === right.part.toolCallId &&
    left.part.messageId === right.part.messageId &&
    left.part.inReplyTo === right.part.inReplyTo &&
    left.part.replyWatchId === right.part.replyWatchId &&
    left.part.mode === right.part.mode &&
    left.part.held === right.part.held &&
    left.part.state === right.part.state
  );
}

function sameSentFacts(
  left: ReadonlyMap<string, SentPartFact>,
  right: ReadonlyMap<string, SentPartFact>
): boolean {
  if (left.size !== right.size) return false;
  for (const [key, value] of left) {
    const other = right.get(key);
    if (!other || !sameSentFact(value, other)) return false;
  }
  return true;
}

function samePreSendTextParts(
  left: readonly TextPartSnapshot[],
  right: readonly TextPartSnapshot[]
): boolean {
  if (left.length !== right.length) return false;
  for (let index = 0; index < left.length; index += 1) {
    const a = left[index]!;
    const b = right[index]!;
    if (a.id !== b.id || a.text !== b.text || a.timestamp !== b.timestamp) return false;
  }
  return true;
}

function significantRowsThroughLastMessage(
  rows: readonly AgentMessageRow[]
): readonly AgentMessageRow[] {
  let lastMessage = -1;
  for (let index = rows.length - 1; index >= 0; index -= 1) {
    if (rows[index]!.class === "message") {
      lastMessage = index;
      break;
    }
  }
  if (lastMessage < 0) return [];
  const result: AgentMessageRow[] = [];
  for (let index = 0; index <= lastMessage; index += 1) {
    const row = rows[index]!;
    if (row.class !== "neutral") result.push(row);
  }
  return result;
}

function sameSignificantTailPrefix(
  left: readonly AgentMessageRow[],
  right: readonly AgentMessageRow[]
): boolean {
  const leftSig = significantRowsThroughLastMessage(left);
  const rightSig = significantRowsThroughLastMessage(right);
  if (leftSig.length !== rightSig.length) return false;
  for (let index = 0; index < leftSig.length; index += 1) {
    const a = leftSig[index]!;
    const b = rightSig[index]!;
    if (a.rowId !== b.rowId || a.class !== b.class) return false;
    if (a.class === "message" && b.class === "message") {
      if (a.receipts !== undefined || b.receipts !== undefined) return false;
    }
    if (a.class === "own-text" && b.class === "own-text") {
      if (a.text !== b.text || a.timestampMs !== b.timestampMs) return false;
    }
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

export interface TailDeltaSnapshot {
  messages: readonly AgentMessageSourceMessage[];
  startLoaded: boolean;
  running: boolean;
  tailFacts: MessageIndexFacts;
  tailRows: readonly AgentMessageRow[];
  index: AgentMessageIndex;
}

/**
 * One tail-delta guard shared by `agentMessageIndex` and `useAgentMessageIndex`.
 * Accepts a live assistant tail replacement only when the prefix is object-identical, the tail
 * keeps its message ID and primary turn ID, and every indexed fact, sent part payload, turn
 * outcome, and significant row up through the last message row is unchanged.
 */
export function canReuseAssistantTail(
  prev: TailDeltaSnapshot,
  messages: readonly AgentMessageSourceMessage[],
  startLoaded: boolean,
  running: boolean,
  nextTailFacts: MessageIndexFacts,
  nextTailRows: readonly AgentMessageRow[]
): boolean {
  if (
    prev.startLoaded !== startLoaded ||
    prev.running !== running ||
    !hasIdenticalPrefix(prev.messages, messages)
  ) {
    return false;
  }
  const prevTail = prev.messages[prev.messages.length - 1]!;
  const nextTail = messages[messages.length - 1]!;
  if (prevTail === nextTail) return true;
  if (prevTail.role !== "assistant" || nextTail.role !== "assistant") return false;
  if (prevTail.id !== nextTail.id) return false;

  const prevFacts = prev.tailFacts;
  if (
    prevFacts.turnId !== nextTailFacts.turnId ||
    prevFacts.authoredId !== nextTailFacts.authoredId
  ) {
    return false;
  }
  if (
    prevFacts.sentReplies.length > 0 ||
    nextTailFacts.sentReplies.length > 0 ||
    prevFacts.steerByRowId.size > 0 ||
    nextTailFacts.steerByRowId.size > 0 ||
    prevFacts.reply !== null ||
    nextTailFacts.reply !== null
  ) {
    return false;
  }
  if (
    prevFacts.statusRunning !== nextTailFacts.statusRunning ||
    !sameStringSet(prevFacts.turnIds, nextTailFacts.turnIds) ||
    !sameStringSet(prevFacts.liveTextOrReasoningTurns, nextTailFacts.liveTextOrReasoningTurns) ||
    !sameStringSet(prevFacts.runningToolTurns, nextTailFacts.runningToolTurns)
  ) {
    return false;
  }
  if (!sameSentFacts(prevFacts.sentByRowId, nextTailFacts.sentByRowId)) return false;
  if (!sameSignificantTailPrefix(prev.tailRows, nextTailRows)) return false;
  return sameTurnOutcomes(deriveTurnOutcomes([prevTail]), deriveTurnOutcomes([nextTail]));
}

interface ReferencedMessagesInfo {
  ids: ReadonlySet<string>;
  sentOnlyIds: ReadonlySet<string>;
  agentMomentIds: ReadonlySet<string>;
}

const referencedInfoByIndex = new WeakMap<AgentMessageIndex, ReferencedMessagesInfo>();

function referencedMessageInfo(index: AgentMessageIndex): ReferencedMessagesInfo {
  const cached = referencedInfoByIndex.get(index);
  if (cached) return cached;
  const ids = new Set<string>();
  const sentIds = new Set<string>();
  const nonSentIds = new Set<string>();
  const agentMomentIds = new Set<string>();
  for (const item of index.itemByKey.values()) {
    const parsed = parseTranscriptRowKey(item.row);
    if (!parsed) continue;
    ids.add(parsed.messageId);
    if (item.source === "sent") sentIds.add(parsed.messageId);
    else nonSentIds.add(parsed.messageId);
  }
  for (const section of index.sections) {
    if (!section.moment) continue;
    const parsed = parseTranscriptRowKey(section.moment.row);
    if (!parsed) continue;
    ids.add(parsed.messageId);
    if (section.moment.writer === "agent") agentMomentIds.add(parsed.messageId);
    else nonSentIds.add(parsed.messageId);
  }
  const sentOnlyIds = new Set<string>();
  for (const id of sentIds) {
    if (!nonSentIds.has(id)) sentOnlyIds.add(id);
  }
  const info: ReferencedMessagesInfo = { ids, sentOnlyIds, agentMomentIds };
  referencedInfoByIndex.set(index, info);
  return info;
}

function sameReferencedSourceMessage(
  prevMsg: AgentMessageSourceMessage | undefined,
  nextMsg: AgentMessageSourceMessage,
  info: ReferencedMessagesInfo
): boolean {
  if (prevMsg === nextMsg) return true;
  if (!prevMsg || !info.sentOnlyIds.has(nextMsg.id)) return false;
  if (prevMsg.role !== "assistant" || nextMsg.role !== "assistant" || prevMsg.id !== nextMsg.id) {
    return false;
  }
  const prevFacts = messageIndexFacts(prevMsg);
  const nextFacts = messageIndexFacts(nextMsg);
  if (
    prevFacts.sentReplies.length > 0 ||
    nextFacts.sentReplies.length > 0 ||
    prevFacts.steerByRowId.size > 0 ||
    nextFacts.steerByRowId.size > 0
  ) {
    return false;
  }
  if (!sameSentFacts(prevFacts.sentByRowId, nextFacts.sentByRowId)) return false;
  if (
    info.agentMomentIds.has(nextMsg.id) &&
    !samePreSendTextParts(prevFacts.preSendTextParts, nextFacts.preSendTextParts)
  ) {
    return false;
  }
  return true;
}

/**
 * Projects only the thread messages that `index` refers to (items and moments), returning
 * `previous` unchanged when every referenced message keeps its identity or only streams
 * unrelated prose after an unchanged send.
 */
export function agentMessageSourcesById(
  messages: readonly AgentMessageSourceMessage[],
  index: AgentMessageIndex,
  previous?: ReadonlyMap<string, AgentMessageSourceMessage>
): ReadonlyMap<string, AgentMessageSourceMessage> {
  const info = referencedMessageInfo(index);
  const { ids } = info;
  if (ids.size === 0) {
    return previous && previous.size === 0 ? previous : new Map();
  }

  if (previous && previous.size === ids.size) {
    let matched = 0;
    let unchanged = true;
    for (const message of messages) {
      if (!ids.has(message.id)) continue;
      if (!sameReferencedSourceMessage(previous.get(message.id), message, info)) {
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
      if (!sameReferencedSourceMessage(previous.get(id), message, info)) {
        unchanged = false;
        break;
      }
    }
    if (unchanged) return previous;
  }
  return next;
}
