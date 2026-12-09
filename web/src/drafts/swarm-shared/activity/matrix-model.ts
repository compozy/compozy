/**
 * Pure domain helpers for participant ordering, playhead edge filtering, Mention Matrix table,
 * and selected-edge message lookup shared by MentionGraph and MentionMatrixTable.
 */
import type { SwarmMentionEdge, SwarmMessage } from "../model";

export function sortParticipantNames(names: Iterable<string>): string[] {
  return [...names].toSorted((a, b) => {
    if (a === "lead") return -1;
    if (b === "lead") return 1;
    if (a === "operator") return 1;
    if (b === "operator") return -1;
    return a.localeCompare(b);
  });
}

export function filterEdgesAtPlayhead(
  edges: readonly SwarmMentionEdge[],
  msgTimeBySeq: ReadonlyMap<number, number>,
  playheadMs: number,
  visibleNames?: ReadonlySet<string>
): SwarmMentionEdge[] {
  const result: SwarmMentionEdge[] = [];
  for (const edge of edges) {
    if (visibleNames && (!visibleNames.has(edge.from) || !visibleNames.has(edge.to))) continue;
    const seqsInWindow = edge.messageSeqs.filter(seq => {
      const t = msgTimeBySeq.get(seq);
      return t === undefined || t <= playheadMs;
    });
    if (edge.messageSeqs.length > 0 && seqsInWindow.length === 0) continue;
    const scaledWeight =
      edge.messageSeqs.length > 0
        ? Math.max(1, Math.round((edge.weight * seqsInWindow.length) / edge.messageSeqs.length))
        : edge.weight;
    result.push({
      ...edge,
      weight: scaledWeight,
      messageSeqs: seqsInWindow,
    });
  }
  return result;
}

export interface MentionMatrixCell {
  from: string;
  to: string;
  edgeId: string | null;
  weight: number;
  messageSeqs: readonly number[];
}

export interface MentionMatrixModel {
  participants: readonly string[];
  rows: readonly {
    from: string;
    totalSent: number;
    cells: readonly MentionMatrixCell[];
  }[];
  maxWeight: number;
  totalMentions: number;
}

/** Builds a square sender x recipient mention matrix for the accessible Table view. */
export function buildMentionMatrix(
  edges: readonly SwarmMentionEdge[],
  messages: readonly SwarmMessage[],
  playheadMs: number
): MentionMatrixModel {
  const msgTimeBySeq = new Map(messages.map(msg => [msg.seq, Date.parse(msg.time)]));
  const filtered = filterEdgesAtPlayhead(edges, msgTimeBySeq, playheadMs);
  const participantSet = new Set<string>();
  const edgeMap = new Map<string, SwarmMentionEdge>();
  let maxWeight = 0;
  let totalMentions = 0;

  for (const edge of filtered) {
    participantSet.add(edge.from);
    participantSet.add(edge.to);
    edgeMap.set(`${edge.from}->${edge.to}`, edge);
    if (edge.weight > maxWeight) maxWeight = edge.weight;
    totalMentions += edge.weight;
  }

  const participants = sortParticipantNames(participantSet);
  const rows = participants.map(from => {
    let totalSent = 0;
    const cells = participants.map(to => {
      const edge = edgeMap.get(`${from}->${to}`);
      const weight = edge?.weight ?? 0;
      totalSent += weight;
      return {
        from,
        to,
        edgeId: edge?.id ?? null,
        weight,
        messageSeqs: edge?.messageSeqs ?? [],
      };
    });
    return { from, totalSent, cells };
  });

  return { participants, rows, maxWeight, totalMentions };
}

/** Resolves messages for a selected edge (directed or pair) from the swarm feed. */
export function selectEdgeMessages(
  messages: readonly SwarmMessage[],
  edge: Pick<SwarmMentionEdge, "from" | "to" | "messageSeqs">
): SwarmMessage[] {
  const seqSet = new Set(edge.messageSeqs);
  const bySeq = messages.filter(msg => seqSet.has(msg.seq));
  if (bySeq.length > 0) return bySeq;
  return messages.filter(
    msg =>
      msg.author.name === edge.from &&
      (msg.mentions.includes(edge.to) || msg.recipients.includes(edge.to))
  );
}
