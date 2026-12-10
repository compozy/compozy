/**
 * Pure `@dagrejs/dagre` top-to-bottom layout and neighborhood-isolation helpers for `GraphBlock`.
 * Switches automatically to compact node geometry above 16 nodes (`_uiux.md` §S4) and returns
 * exact content bounds so the canvas sizes tightly to its graph at 440 px.
 */
import dagre from "@dagrejs/dagre";
import type { Edge, Node } from "@xyflow/react";

import type { CatalogGraphEdge, CatalogGraphNode } from "./catalog-types";

export const COMPACT_THRESHOLD = 16;

export interface GraphNodeData extends Record<string, unknown> {
  node: CatalogGraphNode;
  compact: boolean;
  dimmed: boolean;
  selected: boolean;
}

export interface GraphEdgeData extends Record<string, unknown> {
  edge: CatalogGraphEdge;
  dimmed: boolean;
  selected: boolean;
}

export function buildNeighborhood(
  focusNodeId: string | null,
  edges: readonly CatalogGraphEdge[]
): { nodeIds: Set<string>; edgeIds: Set<string> } | null {
  if (!focusNodeId) return null;
  const nodeIds = new Set<string>([focusNodeId]);
  const edgeIds = new Set<string>();
  for (const edge of edges) {
    if (edge.from === focusNodeId || edge.to === focusNodeId) {
      nodeIds.add(edge.from);
      nodeIds.add(edge.to);
      edgeIds.add(edge.id);
    }
  }
  return { nodeIds, edgeIds };
}

export function layoutCatalogGraph(
  nodes: readonly CatalogGraphNode[],
  edges: readonly CatalogGraphEdge[],
  opts: {
    selectedNodeId: string | null;
    hoveredNodeId: string | null;
    selectedEdgeId: string | null;
  }
): {
  flowNodes: Node<GraphNodeData>[];
  flowEdges: Edge<GraphEdgeData>[];
  compact: boolean;
  contentHeight: number;
} {
  const compact = nodes.length > COMPACT_THRESHOLD;
  const nodeWidth = compact ? 116 : 166;
  const nodeHeight = compact ? 28 : 40;

  const g = new dagre.graphlib.Graph();
  g.setGraph({
    rankdir: "TB",
    ranksep: compact ? 22 : 24,
    nodesep: compact ? 10 : 18,
    marginx: 8,
    marginy: 8,
  });
  g.setDefaultEdgeLabel(() => ({}));

  for (const node of nodes) {
    g.setNode(node.id, { width: nodeWidth, height: nodeHeight });
  }
  for (const edge of edges) {
    if (g.hasNode(edge.from) && g.hasNode(edge.to)) {
      g.setEdge(edge.from, edge.to);
    }
  }
  dagre.layout(g);

  const focusNodeId = opts.hoveredNodeId ?? opts.selectedNodeId;
  const neighborhood = buildNeighborhood(focusNodeId, edges);
  const selectedEdge = opts.selectedEdgeId
    ? (edges.find(e => e.id === opts.selectedEdgeId) ?? null)
    : null;

  let minY = Number.POSITIVE_INFINITY;
  let maxY = Number.NEGATIVE_INFINITY;

  const flowNodes: Node<GraphNodeData>[] = nodes.map((node, idx) => {
    const pos = g.node(node.id);
    const x = pos ? pos.x - nodeWidth / 2 : 0;
    const y = pos ? pos.y - nodeHeight / 2 : idx * (nodeHeight + 24);
    if (y < minY) minY = y;
    if (y + nodeHeight > maxY) maxY = y + nodeHeight;

    let dimmed = false;
    if (neighborhood) {
      dimmed = !neighborhood.nodeIds.has(node.id);
    } else if (selectedEdge) {
      dimmed = node.id !== selectedEdge.from && node.id !== selectedEdge.to;
    }

    return {
      id: node.id,
      type: "catalogNode",
      position: { x, y },
      data: {
        node,
        compact,
        dimmed,
        selected: opts.selectedNodeId === node.id,
      },
      draggable: false,
      selectable: true,
    };
  });

  const flowEdges: Edge<GraphEdgeData>[] = edges.map(edge => {
    let dimmed = false;
    if (neighborhood) {
      dimmed = !neighborhood.edgeIds.has(edge.id);
    } else if (selectedEdge) {
      dimmed = edge.id !== selectedEdge.id;
    }

    return {
      id: edge.id,
      source: edge.from,
      target: edge.to,
      type: "catalogEdge",
      data: {
        edge,
        dimmed,
        selected: opts.selectedEdgeId === edge.id,
      },
    };
  });

  const contentHeight =
    Number.isFinite(minY) && Number.isFinite(maxY) ? Math.max(120, Math.round(maxY - minY)) : 200;

  return { flowNodes, flowEdges, compact, contentHeight };
}
