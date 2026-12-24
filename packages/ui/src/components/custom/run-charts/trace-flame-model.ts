/** Pure model of the flame: one block for the turn and, below it, one block for each call. */
import { buildTurnNode, spanEnd, type TraceNode } from "./trace-model";
import type { TraceTurn } from "./trace-types";

/** A running turn keeps this free part at the right, so its edge can move. */
const LIVE_HEADROOM = 1.06;
/** Free part at each side of a zoomed block. */
const ZOOM_PAD = 0.04;
const MIN_SPAN_MS = 1_000;

export const FLAME_LANE_PX = 24;

export function flameHeight(lanes: number): number {
  return lanes * FLAME_LANE_PX - 4;
}

export interface FlameBlock {
  node: TraceNode;
  /** `0` is the turn. Calls that ran at the same time take more lanes. */
  lane: number;
}

export interface FlameDomain {
  start: number;
  range: number;
}

export interface FlameLayout {
  blocks: readonly FlameBlock[];
  lanes: number;
}

/** Each call takes the first lane that is free at its start. */
export function flameLayout(turn: TraceTurn, color: string, now: number): FlameLayout {
  const root = buildTurnNode(turn, color, now);
  const free: number[] = [];
  const blocks: FlameBlock[] = [{ node: root, lane: 0 }];
  for (const node of root.children) {
    if (node.kind === "note") continue;
    const open = free.findIndex(end => end <= node.start);
    const lane = open < 0 ? free.length : open;
    free[lane] = spanEnd(node, now);
    blocks.push({ node, lane: lane + 1 });
  }
  return { blocks, lanes: free.length + 1 };
}

/** The visible time: the full turn, or one block with a small free part at each side. */
export function flameDomain(turn: TraceTurn, zoomed: TraceNode | null, now: number): FlameDomain {
  const span = zoomed ?? turn;
  const length = Math.max(MIN_SPAN_MS, spanEnd(span, now) - span.start);
  if (zoomed && zoomed.kind !== "turn") {
    const pad = length * ZOOM_PAD;
    return { start: span.start - pad, range: length + pad * 2 };
  }
  return { start: span.start, range: turn.state === "running" ? length * LIVE_HEADROOM : length };
}

/** Time of the turn that no visible call and no model time covers. */
export function ownTime(node: TraceNode, now: number): number {
  let covered = 0;
  let cursor = node.start;
  for (const child of node.children) {
    const end = spanEnd(child, now);
    covered += Math.max(0, end - Math.max(cursor, child.start));
    cursor = Math.max(cursor, end);
  }
  return Math.max(0, spanEnd(node, now) - node.start - covered);
}
