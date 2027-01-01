// What a mark says about its messages, and how to go from one mark to the next one. Each app
// writes the words.

import type {
  AgentMessageIndex,
  AgentMessageItem,
  AgentMessageMark,
  AgentMessagePeer,
} from "./agent-message-types";

/** A mark shows one face for each session, up to this number. */
const MAX_VISIBLE_FACES = 6;

export interface AgentMessageMarkFaceSummary {
  peerKey: string;
  peer: AgentMessagePeer;
  firstItemKey: string;
  count: number;
}

export interface AgentMessageMarkSummary {
  firstItemKey: string;
  total: number;
  failedCount: number;
  visibleFaces: readonly AgentMessageMarkFaceSummary[];
  overflowCount: number;
}

function markPeerKey(peer: AgentMessagePeer): string {
  const computer = peer.computerId
    ? `id:${peer.computerId}`
    : peer.computerName
      ? `name:${peer.computerName}`
      : "";
  return `${computer}\u001f${peer.sessionId}`;
}

/** Summarizes a mark's messages in first-seen session order (one face per session, max 6). */
export function summarizeAgentMessageMark(
  mark: AgentMessageMark,
  index: AgentMessageIndex
): AgentMessageMarkSummary {
  const faces: AgentMessageMarkFaceSummary[] = [];
  const byPeer = new Map<string, AgentMessageMarkFaceSummary>();
  let total = 0;
  let failedCount = 0;
  for (const key of mark.itemKeys) {
    const item = index.itemByKey.get(key);
    if (!item) continue;
    total += 1;
    if (item.send === "failed") failedCount += 1;
    for (const peer of item.peers) {
      const peerKey = markPeerKey(peer);
      const existing = byPeer.get(peerKey);
      if (existing) {
        existing.count += 1;
      } else {
        const entry: AgentMessageMarkFaceSummary = {
          peerKey,
          peer,
          firstItemKey: item.key,
          count: 1,
        };
        byPeer.set(peerKey, entry);
        faces.push(entry);
      }
    }
  }
  return {
    firstItemKey: mark.itemKeys[0] ?? "",
    total,
    failedCount,
    visibleFaces: faces.slice(0, MAX_VISIBLE_FACES),
    overflowCount: Math.max(0, faces.length - MAX_VISIBLE_FACES),
  };
}

/** Finds the item in `index` closest in time to `referenceTimestampMs`, or the first loaded item. */
export function nearestAgentMessageItem(
  index: AgentMessageIndex,
  referenceTimestampMs: number | null
): AgentMessageItem | null {
  let firstItem: AgentMessageItem | null = null;
  let bestItem: AgentMessageItem | null = null;
  let bestDistance = Number.POSITIVE_INFINITY;
  for (const section of index.sections) {
    for (const item of section.items) {
      if (firstItem === null) firstItem = item;
      if (
        referenceTimestampMs !== null &&
        item.timestampMs !== null &&
        Number.isFinite(item.timestampMs)
      ) {
        const distance = Math.abs(item.timestampMs - referenceTimestampMs);
        if (distance < bestDistance) {
          bestDistance = distance;
          bestItem = item;
        }
      }
    }
  }
  return bestItem ?? firstItem;
}

/** Active item for the time range and the mark navigation (visible item when loaded, else target). */
export function resolveActiveItemKey(
  index: AgentMessageIndex,
  targetKey: string | null,
  visibleKey: string | null
): string | null {
  if (visibleKey && index.itemByKey.has(visibleKey)) return visibleKey;
  if (targetKey && index.itemByKey.has(targetKey)) return targetKey;
  return null;
}

/** Previous and next marks relative to `activeItemKey`, including items outside a mark (R4/R5). */
export function resolveMarkNavigation(
  index: AgentMessageIndex,
  activeItemKey: string | null
): { previousMark: AgentMessageMark | null; nextMark: AgentMessageMark | null } {
  if (!activeItemKey || index.marks.length === 0) {
    return { previousMark: null, nextMark: null };
  }
  const activeMark = index.markOfItem.get(activeItemKey) ?? null;
  if (activeMark) {
    const markIndex = index.marks.findIndex(mark => mark.anchor === activeMark.anchor);
    return {
      previousMark: markIndex > 0 ? (index.marks[markIndex - 1] ?? null) : null,
      nextMark:
        markIndex >= 0 && markIndex < index.marks.length - 1
          ? (index.marks[markIndex + 1] ?? null)
          : null,
    };
  }
  let seenActive = false;
  let previousMark: AgentMessageMark | null = null;
  let nextMark: AgentMessageMark | null = null;
  for (const section of index.sections) {
    for (const item of section.items) {
      if (item.key === activeItemKey) {
        seenActive = true;
        continue;
      }
      const mark = index.markOfItem.get(item.key) ?? null;
      if (!mark) continue;
      if (!seenActive) {
        previousMark = mark;
      } else {
        nextMark = mark;
        return { previousMark, nextMark };
      }
    }
  }
  return { previousMark, nextMark };
}

/** The first and the last time of the section that holds `itemKey`, or null without a time. */
export function agentMessageSectionSpan(
  index: AgentMessageIndex,
  itemKey: string | null
): { fromMs: number; toMs: number } | null {
  if (!itemKey) return null;
  const section = index.sections.find(candidate =>
    candidate.items.some(item => item.key === itemKey)
  );
  let fromMs: number | null = null;
  let toMs = 0;
  for (const { timestampMs } of section?.items ?? []) {
    if (timestampMs === null || !Number.isFinite(timestampMs) || timestampMs <= 0) continue;
    fromMs ??= timestampMs;
    toMs = timestampMs;
  }
  return fromMs === null ? null : { fromMs, toMs };
}
