// Summarizes the hidden agent messages behind one transcript mark (`_uiux.md` S1).

import type {
  AgentMessageIndex,
  AgentMessageMark as AgentMessageMarkData,
  AgentMessagePeer,
} from "@/systems/session/lib/agent-message-types";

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
  mark: AgentMessageMarkData,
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
