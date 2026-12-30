// Structural equality over `AgentMessageIndex` so `createThreadStableValue` keeps the exact
// same object identity across stream deltas that do not change any agent message or mark.

import type {
  AgentMessageIndex,
  AgentMessageItem,
  AgentMessageMark,
  AgentMessageMoment,
  AgentMessagePeer,
  AgentMessageSection,
} from "./agent-message-types";

function sameStrings(left: readonly string[], right: readonly string[]): boolean {
  return left.length === right.length && left.every((value, index) => value === right[index]);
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
