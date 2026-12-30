// Query helpers over `AgentMessageIndex`: inferred context (`contextOf`), transcript row lookup
// (`itemOfRow`), and the agent talk that started a turn (`talkOfTurn`).

import { getLocale } from "@compozy/i18n";

import { messageIndexFacts, peerIdentityKey } from "./agent-message-facts";
import { isSessionSteerSender } from "./agent-message-links";
import {
  transcriptRowKey,
  type AgentMessageIndex,
  type AgentMessageItem,
  type AgentMessagePeer,
  type AgentMessageSourceMessage,
  type TranscriptRowKey,
} from "./agent-message-types";
import { steerProvenanceForMessages } from "./steer-provenance-cache";

const MAX_CONTEXT_AGE_MS = 10 * 60 * 1000;

const rowLookupByIndex = new WeakMap<
  AgentMessageIndex,
  ReadonlyMap<TranscriptRowKey, AgentMessageItem>
>();
const orderedItemsByIndex = new WeakMap<AgentMessageIndex, readonly AgentMessageItem[]>();

function orderedItems(index: AgentMessageIndex): readonly AgentMessageItem[] {
  const cached = orderedItemsByIndex.get(index);
  if (cached) return cached;
  const items: AgentMessageItem[] = [];
  for (const section of index.sections) {
    for (const item of section.items) items.push(item);
  }
  orderedItemsByIndex.set(index, items);
  return items;
}

function sharesPeer(
  left: readonly AgentMessagePeer[],
  right: readonly AgentMessagePeer[]
): boolean {
  if (left.length === 1 && right.length === 1) {
    return peerIdentityKey(left[0]!) === peerIdentityKey(right[0]!);
  }
  const rightKeys = new Set(right.map(peerIdentityKey));
  return left.some(peer => rightKeys.has(peerIdentityKey(peer)));
}

/** The last message from the other side, at most 10 minutes older. An inference, never a recorded link. */
export function contextOf(index: AgentMessageIndex, key: string): AgentMessageItem | null {
  const target = index.itemByKey.get(key);
  if (!target || target.answers.length > 0 || target.verb === "answers") return null;
  if (target.timestampMs === null) return null;

  const items = orderedItems(index);
  const position = items.indexOf(target);
  if (position <= 0) return null;

  for (let cursor = position - 1; cursor >= 0; cursor -= 1) {
    const candidate = items[cursor]!;
    if (candidate.direction === target.direction) continue;
    if (!sharesPeer(candidate.peers, target.peers)) continue;
    if (candidate.timestampMs === null) return null;
    const ageMs = target.timestampMs - candidate.timestampMs;
    return ageMs >= 0 && ageMs <= MAX_CONTEXT_AGE_MS ? candidate : null;
  }
  return null;
}

/** The item that draws a transcript row (or a whole message when rowId is null). Null for a visible row that is no item. */
export function itemOfRow(
  index: AgentMessageIndex,
  row: TranscriptRowKey
): AgentMessageItem | null {
  let lookup = rowLookupByIndex.get(index);
  if (!lookup) {
    const built = new Map<TranscriptRowKey, AgentMessageItem>();
    for (const item of index.itemByKey.values()) {
      if (!built.has(item.row)) built.set(item.row, item);
    }
    rowLookupByIndex.set(index, built);
    lookup = built;
  }
  return lookup.get(row) ?? null;
}

/** The first agent message that started or joined the turn of a question. Null when an operator started it or it is not loaded. */
export function talkOfTurn(
  index: AgentMessageIndex,
  messages: readonly AgentMessageSourceMessage[],
  turnId: string
): AgentMessageItem | null {
  const normalizedTurnId = turnId.trim();
  if (!normalizedTurnId || index.itemByKey.size === 0) return null;

  const allFacts = messages.map(messageIndexFacts);
  const steerIndex = steerProvenanceForMessages(messages, getLocale());

  const assistantIndex = messages.findIndex(
    (message, idx) =>
      message.role === "assistant" &&
      (message.id === normalizedTurnId || allFacts[idx]!.turnIds.has(normalizedTurnId))
  );

  for (let messageIndex = 0; messageIndex < messages.length; messageIndex += 1) {
    const facts = allFacts[messageIndex]!;
    if (facts.operator && facts.turnId === normalizedTurnId) return null;
  }

  let fallbackInbound: AgentMessageItem | null = null;
  if (assistantIndex > 0) {
    const crossesAssistant = normalizedTurnId.startsWith("clarify:");
    let seenPrompt = false;
    for (let cursor = assistantIndex - 1; cursor >= 0; cursor -= 1) {
      const candidate = messages[cursor]!;
      const facts = allFacts[cursor]!;
      if (candidate.role === "assistant") {
        if (seenPrompt || !crossesAssistant) break;
        continue;
      }
      seenPrompt = true;
      if (!crossesAssistant && facts.turnId && facts.turnId !== normalizedTurnId) break;
      if (facts.operator) return null;
      const item = itemOfRow(index, transcriptRowKey(candidate.id, null));
      if (item && item.direction === "in") fallbackInbound = item;
    }
  }

  for (let messageIndex = 0; messageIndex < messages.length; messageIndex += 1) {
    const message = messages[messageIndex]!;
    const facts = allFacts[messageIndex]!;

    if (facts.turnId === normalizedTurnId) {
      const item = itemOfRow(index, transcriptRowKey(message.id, null));
      if (item && item.direction === "in") return item;
    }

    if (message.role === "user" && facts.origin) {
      const steer = steerIndex.forMessage(message);
      if (steer?.targetTurnId === normalizedTurnId) {
        const item = itemOfRow(index, transcriptRowKey(message.id, null));
        if (item && item.direction === "in") return item;
      }
    }

    if (message.role === "assistant") {
      for (const [rowId, cluster] of facts.steerByRowId) {
        const matched = steerIndex
          .receiptsForCluster(cluster.firstData, cluster.count)
          .some(
            receipt =>
              isSessionSteerSender(receipt.sender) &&
              (receipt.targetTurnId === normalizedTurnId || cluster.turnId === normalizedTurnId)
          );
        if (matched) {
          const item = itemOfRow(index, transcriptRowKey(message.id, rowId));
          if (item && item.direction === "in") return item;
        }
      }
    }
  }

  return fallbackInbound;
}
