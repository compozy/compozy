/** Places of the graph. They depend on the data and the width, never on the selection. */
import dagre from "@dagrejs/dagre";

import type { GraphEdge, GraphNode } from "../case-tracking-shared/model";

/** Below this zoom a name stops being readable. The Swarm graph uses the same limit. */
const READABLE_ZOOM = 0.85;
const MARGIN = 10;

export type GraphDensity = "card" | "avatar";
type Direction = "LR" | "TB";

const SIZE = {
  card: { width: 172, height: 54, line: 16, ranksep: 46, nodesep: 20 },
  avatar: { width: 40, height: 40, line: 0, ranksep: 34, nodesep: 22 },
} as const;

export interface LooseEnd {
  id: string;
  /** The node whose request has no recorded caller. */
  to: string;
}

export interface GraphPlacement {
  density: GraphDensity;
  direction: Direction;
  zoom: number;
  width: number;
  height: number;
  at: ReadonlyMap<string, { x: number; y: number; width: number; height: number }>;
}

const BEND = 9;

/** How far each agent moves the bend of its lines: agents of one rank share the gap after it. */
export function bendsOf({ at, direction }: GraphPlacement): (source: string) => number {
  const rank = (id: string) => at.get(id)?.[direction === "LR" ? "x" : "y"];
  const across = (id: string) => at.get(id)?.[direction === "LR" ? "y" : "x"] ?? 0;
  return source => {
    const peers = [...at.keys()].filter(id => rank(id) === rank(source));
    const order = peers.toSorted((a, b) => across(a) - across(b)).indexOf(source);
    return (order - (peers.length - 1) / 2) * BEND;
  };
}

export const looseEndsOf = (nodes: readonly GraphNode[]): LooseEnd[] =>
  nodes.flatMap(node =>
    node.unknown_callers > 0 ? [{ id: `loose-${node.id}`, to: node.id }] : []
  );

function place(
  nodes: readonly GraphNode[],
  edges: readonly GraphEdge[],
  density: GraphDensity,
  direction: Direction,
  scale: number,
  extraLines: ReadonlyMap<string, number>
) {
  const size = SIZE[density];
  const graph = new dagre.graphlib.Graph();
  graph.setGraph({
    rankdir: direction,
    ranksep: size.ranksep,
    nodesep: size.nodesep,
    marginx: MARGIN,
    marginy: MARGIN,
  });
  graph.setDefaultEdgeLabel(() => ({}));
  const width = density === "card" ? size.width * scale : size.width;
  for (const node of nodes) {
    const height = size.height + (extraLines.get(node.id) ?? 0) * size.line;
    graph.setNode(node.id, { width, height: density === "card" ? height * scale : height });
  }
  for (const edge of edges)
    graph.setEdge(edge.from, edge.to, { weight: edge.on_main_path ? 3 : 1 });
  for (const { id, to } of looseEndsOf(nodes)) {
    graph.setNode(id, { width: 22, height: 22 });
    graph.setEdge(id, to);
  }
  dagre.layout(graph);
  const at = new Map(
    graph.nodes().map(id => {
      const box = graph.node(id);
      return [id, { ...box, x: box.x - box.width / 2, y: box.y - box.height / 2 }] as const;
    })
  );
  const bounds = graph.graph();
  return { at, width: Math.max(1, bounds.width ?? 0), height: Math.max(1, bounds.height ?? 0) };
}

const ORDER: readonly [GraphDensity, Direction][] = [
  ["card", "LR"],
  ["card", "TB"],
  ["avatar", "LR"],
  ["avatar", "TB"],
];

/** Left to right while the names stay readable, then top to bottom, then avatars only. */
export function placeGraph(
  nodes: readonly GraphNode[],
  edges: readonly GraphEdge[],
  width: number,
  scale: number,
  /** Lines of a node after its name and its attempts: the role and the outcomes. */
  extraLines: ReadonlyMap<string, number>
): GraphPlacement {
  let last: GraphPlacement | null = null;
  for (const [density, direction] of ORDER) {
    const laid = place(nodes, edges, density, direction, scale, extraLines);
    const zoom = Math.min(1, width / laid.width);
    last = { ...laid, density, direction, zoom };
    if (zoom >= READABLE_ZOOM) return last;
  }
  return (
    last ?? { density: "avatar", direction: "TB", zoom: 1, width: 1, height: 1, at: new Map() }
  );
}
