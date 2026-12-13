import dagre from "@dagrejs/dagre";
import type { Edge, Node } from "@xyflow/react";

import type { DagNodeStatus } from "@compozy/ui";

import { sliceStateToCriticalStatus } from "../spec-cycle-shared/fixtures/snapshots";
import type { SpecSlice } from "../spec-cycle-shared/model";

export interface SliceDagNodeData extends Record<string, unknown> {
  slice: SpecSlice;
  status: DagNodeStatus;
  critical: boolean;
  selected: boolean;
  dimmed: boolean;
  compact: boolean;
}

export interface SliceDagEdgeData extends Record<string, unknown> {
  critical: boolean;
  highlighted: boolean;
  dimmed: boolean;
}

export interface SliceDagGraph {
  nodes: Node<SliceDagNodeData>[];
  edges: Edge<SliceDagEdgeData>[];
  criticalIds: ReadonlySet<string>;
  width: number;
  height: number;
  compact: boolean;
  /** True when the Dagre graph exceeds a narrow 432 px panel and uses horizontal pan + edge fade. */
  needsHorizontalPan: boolean;
}

const NODE_W = 124;
const NODE_SEP = 12;
const EDGE_SEP = 12;
const MARGIN_X = 16;
const MARGIN_Y = 16;
const NARROW_PANEL_INNER_W = 432;

/** Finds the longest dependency chain in the slice DAG to emphasize the critical path. */
export function computeCriticalSliceIds(slices: readonly SpecSlice[]): Set<string> {
  const byId = new Map(slices.map(s => [s.id, s]));
  const depth = new Map<string, number>();
  const bestPred = new Map<string, string | null>();

  const visit = (id: string, stack = new Set<string>()): number => {
    const cached = depth.get(id);
    if (cached !== undefined) return cached;
    if (stack.has(id)) return 1;
    stack.add(id);
    const slice = byId.get(id);
    let maxPrev = 0;
    let pick: string | null = null;
    for (const dep of slice?.dependsOn ?? []) {
      if (!byId.has(dep)) continue;
      const d = visit(dep, stack);
      if (d > maxPrev) {
        maxPrev = d;
        pick = dep;
      }
    }
    stack.delete(id);
    const total = maxPrev + (slice ? Math.max(1, Math.round(slice.durationMs / 60_000)) : 1);
    depth.set(id, total);
    bestPred.set(id, pick);
    return total;
  };

  let tip: string | null = null;
  let maxScore = -1;
  for (const slice of slices) {
    const score = visit(slice.id);
    if (score > maxScore) {
      maxScore = score;
      tip = slice.id;
    }
  }

  const critical = new Set<string>();
  while (tip) {
    critical.add(tip);
    tip = bestPred.get(tip) ?? null;
  }
  return critical;
}

/** Collects upstream ancestors and downstream dependents of `focusId` for hover/select cone highlight. */
function collectConnectedIds(
  slices: readonly SpecSlice[],
  focusId: string | null
): Set<string> | null {
  if (!focusId) return null;
  const byId = new Map(slices.map(s => [s.id, s]));
  const children = new Map<string, string[]>();
  for (const slice of slices) {
    for (const dep of slice.dependsOn) {
      const list = children.get(dep) ?? [];
      list.push(slice.id);
      children.set(dep, list);
    }
  }

  const keep = new Set<string>([focusId]);
  const upQueue = [focusId];
  while (upQueue.length > 0) {
    const cur = upQueue.pop()!;
    for (const dep of byId.get(cur)?.dependsOn ?? []) {
      if (!keep.has(dep) && byId.has(dep)) {
        keep.add(dep);
        upQueue.push(dep);
      }
    }
  }
  const downQueue = [focusId];
  while (downQueue.length > 0) {
    const cur = downQueue.pop()!;
    for (const child of children.get(cur) ?? []) {
      if (!keep.has(child)) {
        keep.add(child);
        downQueue.push(child);
      }
    }
  }
  return keep;
}

/**
 * Real top-to-bottom Dagre dependency layout: preserves parallel branches side by side
 * with 124 px readable nodes. Fits inside 390–480 px panels with >= 16 px padding for
 * standard specs, and switches to horizontal pan + edge fade on high-volume wide graphs.
 */
export function buildSliceDagLayout(
  slices: readonly SpecSlice[],
  selectedId: string | null,
  hoveredId: string | null
): SliceDagGraph {
  const compact = slices.length > 12;
  const nodeH = compact ? 52 : 56;
  const rankSep = compact ? 38 : 42;
  const criticalIds = computeCriticalSliceIds(slices);
  const focusId = hoveredId ?? selectedId;
  const connected = collectConnectedIds(slices, focusId);
  const sliceIds = new Set(slices.map(s => s.id));

  const graph = new dagre.graphlib.Graph();
  graph.setDefaultEdgeLabel(() => ({}));
  graph.setGraph({
    rankdir: "TB",
    nodesep: NODE_SEP,
    edgesep: EDGE_SEP,
    ranksep: rankSep,
    marginx: MARGIN_X,
    marginy: MARGIN_Y,
  });

  for (const slice of slices) {
    graph.setNode(slice.id, { width: NODE_W, height: nodeH });
  }
  for (const slice of slices) {
    for (const dep of slice.dependsOn) {
      if (sliceIds.has(dep)) {
        graph.setEdge(dep, slice.id);
      }
    }
  }

  if (slices.length > 0) {
    dagre.layout(graph);
  }

  let maxRight = MARGIN_X * 2;
  let maxBottom = MARGIN_Y * 2;
  const nodes: Node<SliceDagNodeData>[] = slices.map(slice => {
    const pos = graph.node(slice.id) as { x: number; y: number } | undefined;
    const x = pos ? Math.round(pos.x - NODE_W / 2) : MARGIN_X;
    const y = pos ? Math.round(pos.y - nodeH / 2) : MARGIN_Y;
    maxRight = Math.max(maxRight, x + NODE_W + MARGIN_X);
    maxBottom = Math.max(maxBottom, y + nodeH + MARGIN_Y);
    const dimmed = connected !== null && !connected.has(slice.id);

    return {
      id: slice.id,
      type: "sliceNode",
      position: { x, y },
      data: {
        slice,
        status: sliceStateToCriticalStatus(slice.state),
        critical: criticalIds.has(slice.id),
        selected: selectedId === slice.id,
        dimmed,
        compact,
      },
    };
  });

  const edges: Edge<SliceDagEdgeData>[] = [];
  for (const slice of slices) {
    for (const dep of slice.dependsOn) {
      if (!sliceIds.has(dep)) continue;
      const isCritical = criticalIds.has(dep) && criticalIds.has(slice.id);
      const isHighlighted = connected !== null && connected.has(dep) && connected.has(slice.id);
      const dimmed = connected !== null && !isHighlighted;
      edges.push({
        id: `${dep}->${slice.id}`,
        source: dep,
        target: slice.id,
        type: "sliceEdge",
        animated: false,
        data: { critical: isCritical, highlighted: isHighlighted, dimmed },
      });
    }
  }

  const graphMeta = graph.graph();
  const totalW = Math.max(maxRight, Math.ceil(graphMeta.width ?? 0));
  const totalH = Math.max(260, maxBottom, Math.ceil(graphMeta.height ?? 0));

  return {
    nodes,
    edges,
    criticalIds,
    width: totalW,
    height: totalH + 20,
    compact,
    needsHorizontalPan: totalW > NARROW_PANEL_INNER_W,
  };
}
