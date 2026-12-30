// Query helpers over `AgentMessageIndex`: inferred context (`contextOf`), transcript row lookup
// (`itemOfRow`), and the agent talk that started a turn (`talkOfTurn`).

import { getLocale } from "@compozy/i18n";

import { messageIndexFacts, peerIdentityKey } from "./agent-message-facts";
import {
  transcriptRowKey,
  type AgentMessageIndex,
  type AgentMessageItem,
  type AgentMessageSourceMessage,
  type TranscriptRowKey,
} from "./agent-message-types";
import type { SteerProvenanceIndex } from "./steer-provenance";
import { steerProvenanceForMessages } from "./steer-provenance-cache";

const MAX_CONTEXT_AGE_MS = 10 * 60 * 1000;
const CLARIFY_TURN_PREFIX = "clarify:";

const rowLookupByIndex = new WeakMap<
  AgentMessageIndex,
  ReadonlyMap<TranscriptRowKey, AgentMessageItem>
>();
const contextByIndex = new WeakMap<AgentMessageIndex, ReadonlyMap<string, AgentMessageItem>>();

interface PeerCursor {
  item: AgentMessageItem;
  order: number;
}

function buildContextMap(index: AgentMessageIndex): ReadonlyMap<string, AgentMessageItem> {
  const contexts = new Map<string, AgentMessageItem>();
  const latestInByPeer = new Map<string, PeerCursor>();
  const latestOutByPeer = new Map<string, PeerCursor>();
  let order = 0;

  for (const section of index.sections) {
    for (const item of section.items) {
      const ownMap = item.direction === "in" ? latestInByPeer : latestOutByPeer;
      const oppositeMap = item.direction === "in" ? latestOutByPeer : latestInByPeer;
      const peerKeys = item.peers.map(peerIdentityKey);

      if (item.answers.length === 0 && item.verb !== "answers" && item.timestampMs !== null) {
        let best: PeerCursor | null = null;
        for (const peerKey of peerKeys) {
          const candidate = oppositeMap.get(peerKey);
          if (candidate && (best === null || candidate.order > best.order)) {
            best = candidate;
          }
        }
        if (best && best.item.timestampMs !== null) {
          const ageMs = item.timestampMs - best.item.timestampMs;
          if (ageMs >= 0 && ageMs <= MAX_CONTEXT_AGE_MS) {
            contexts.set(item.key, best.item);
          }
        }
      }

      const entry: PeerCursor = { item, order };
      order += 1;
      for (const peerKey of peerKeys) {
        ownMap.set(peerKey, entry);
      }
    }
  }

  return contexts;
}

/** The last message from the other side, at most 10 minutes older. An inference, never a recorded link. */
export function contextOf(index: AgentMessageIndex, key: string): AgentMessageItem | null {
  let contexts = contextByIndex.get(index);
  if (!contexts) {
    contexts = buildContextMap(index);
    contextByIndex.set(index, contexts);
  }
  return contexts.get(key) ?? null;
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

function assistantNonClarifyTurnId(
  message: AgentMessageSourceMessage,
  facts: ReturnType<typeof messageIndexFacts>
): string | null {
  if (facts.turnId && !facts.turnId.startsWith(CLARIFY_TURN_PREFIX)) return facts.turnId;
  for (const id of facts.turnIds) {
    if (!id.startsWith(CLARIFY_TURN_PREFIX)) return id;
  }
  return message.id && !message.id.startsWith(CLARIFY_TURN_PREFIX) ? message.id : null;
}

function enclosingNonClarifyTurnId(
  messages: readonly AgentMessageSourceMessage[],
  allFacts: readonly ReturnType<typeof messageIndexFacts>[],
  steerIndex: SteerProvenanceIndex,
  beforeIndex: number
): string | null {
  for (let cursor = beforeIndex - 1; cursor >= 0; cursor -= 1) {
    const candidate = messages[cursor]!;
    if (candidate.role === "assistant") {
      const turnId = assistantNonClarifyTurnId(candidate, allFacts[cursor]!);
      if (turnId) return turnId;
      continue;
    }
    const steer = steerIndex.forMessage(candidate);
    if (steer?.targetTurnId && !steer.targetTurnId.startsWith(CLARIFY_TURN_PREFIX)) {
      return steer.targetTurnId;
    }
    return null;
  }
  return null;
}

function findFirstAssistantIndex(
  messages: readonly AgentMessageSourceMessage[],
  allFacts: readonly ReturnType<typeof messageIndexFacts>[],
  turnId: string
): number {
  return messages.findIndex(
    (message, idx) =>
      message.role === "assistant" && (message.id === turnId || allFacts[idx]!.turnIds.has(turnId))
  );
}

/** The first agent message that started the turn of a question. Null when an operator started it or it is not loaded. */
export function talkOfTurn(
  index: AgentMessageIndex,
  messages: readonly AgentMessageSourceMessage[],
  turnId: string
): AgentMessageItem | null {
  const normalizedTurnId = turnId.trim();
  if (!normalizedTurnId || index.itemByKey.size === 0) return null;

  const allFacts = messages.map(messageIndexFacts);
  const steerIndex = steerProvenanceForMessages(messages, getLocale());

  const initialAssistantIndex = findFirstAssistantIndex(messages, allFacts, normalizedTurnId);
  const enclosingTurnId =
    normalizedTurnId.startsWith(CLARIFY_TURN_PREFIX) && initialAssistantIndex > 0
      ? enclosingNonClarifyTurnId(messages, allFacts, steerIndex, initialAssistantIndex)
      : null;
  const effectiveTurnId = enclosingTurnId ?? normalizedTurnId;
  const assistantIndex =
    effectiveTurnId === normalizedTurnId
      ? initialAssistantIndex
      : findFirstAssistantIndex(messages, allFacts, effectiveTurnId);

  for (let messageIndex = 0; messageIndex < messages.length; messageIndex += 1) {
    const facts = allFacts[messageIndex]!;
    if (facts.operator && facts.turnId === effectiveTurnId) return null;
  }

  const startLoaded = index.startLoaded === true;

  if (assistantIndex >= 0) {
    let startingInbound: AgentMessageItem | null = null;
    let hitTurnBoundary = false;
    for (let cursor = assistantIndex - 1; cursor >= 0; cursor -= 1) {
      const candidate = messages[cursor]!;
      const facts = allFacts[cursor]!;
      if (candidate.role === "assistant") {
        hitTurnBoundary = true;
        break;
      }
      if (facts.turnId && facts.turnId !== effectiveTurnId) {
        hitTurnBoundary = true;
        break;
      }
      if (facts.operator) return null;
      const item = itemOfRow(index, transcriptRowKey(candidate.id, null));
      if (item && item.direction === "in") startingInbound = item;
    }
    if (!hitTurnBoundary && !startLoaded) return null;
    return startingInbound;
  }

  for (let messageIndex = 0; messageIndex < messages.length; messageIndex += 1) {
    const message = messages[messageIndex]!;
    const facts = allFacts[messageIndex]!;
    if (facts.turnId === effectiveTurnId) {
      if (!startLoaded) {
        let hitTurnBoundary = false;
        for (let cursor = messageIndex - 1; cursor >= 0; cursor -= 1) {
          const prev = messages[cursor]!;
          const prevFacts = allFacts[cursor]!;
          if (
            prev.role === "assistant" ||
            (prevFacts.turnId && prevFacts.turnId !== effectiveTurnId)
          ) {
            hitTurnBoundary = true;
            break;
          }
          if (prevFacts.operator) return null;
        }
        if (!hitTurnBoundary) return null;
      }
      const item = itemOfRow(index, transcriptRowKey(message.id, null));
      if (item && item.direction === "in") return item;
    }
  }

  return null;
}
