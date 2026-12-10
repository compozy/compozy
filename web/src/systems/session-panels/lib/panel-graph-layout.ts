import dagre from "@dagrejs/dagre";
import type { Edge, Node } from "@xyflow/react";

import type { PanelBlock, PanelEdge, PanelNode } from "../types";

/** Above this many nodes the graph uses the compact layout (US-023 EC-2, UT-049). */
export const PANEL_GRAPH_COMPACT_THRESHOLD = 16;

/** Below this zoom a compact graph drops its names and shows avatars only. */
const READABLE_ZOOM = 0.85;

const GEOMETRY = {
  regular: { width: 166, height: 40, ranksep: 24, nodesep: 18 },
  compact: { width: 116, height: 28, ranksep: 22, nodesep: 10 },
  avatar: { width: 28, height: 28, ranksep: 22, nodesep: 12 },
} as const;

export type PanelGraphDensity = keyof typeof GEOMETRY;

/** One edge of the block with its stable key (`from→to`); repeated pairs add their weights. */
export interface PanelGraphLink {
  key: string;
  from: string;
  to: string;
  weight: number;
}

export interface PanelGraphNodeData extends Record<string, unknown> {
  node: PanelNode;
  density: PanelGraphDensity;
  dimmed: boolean;
  selected: boolean;
  /** An avatar-only node shows its name while hovered or selected. */
  showName: boolean;
}

export interface PanelGraphEdgeData extends Record<string, unknown> {
  link: PanelGraphLink;
  dimmed: boolean;
  selected: boolean;
}

export interface PanelGraphSelection {
  nodeId: string | null;
  edgeKey: string | null;
  hoveredNodeId: string | null;
}

export interface PanelGraphLayout {
  nodes: Node<PanelGraphNodeData>[];
  edges: Edge<PanelGraphEdgeData>[];
  links: PanelGraphLink[];
  compact: boolean;
  density: PanelGraphDensity;
  height: number;
}

export function panelGraphLinkKey(from: string, to: string): string {
  return `${from}→${to}`;
}

/**
 * The block's edges between known nodes, one per ordered pair, sorted by key. The canvas and the
 * table alternative both read this list, so they always show the same counts (UT-049).
 */
export function panelGraphLinks(
  nodes: readonly PanelNode[],
  edges: readonly PanelEdge[]
): PanelGraphLink[] {
  const known = new Set(nodes.map(node => node.id));
  const byKey = new Map<string, PanelGraphLink>();
  for (const edge of edges) {
    if (!known.has(edge.from) || !known.has(edge.to)) continue;
    const key = panelGraphLinkKey(edge.from, edge.to);
    const weight = Number.isFinite(edge.weight) ? edge.weight : 0;
    const current = byKey.get(key);
    if (current) current.weight += weight;
    else byKey.set(key, { key, from: edge.from, to: edge.to, weight });
  }
  return [...byKey.values()].sort((a, b) => a.key.localeCompare(b.key));
}

function byId(a: PanelNode, b: PanelNode): number {
  return a.id.localeCompare(b.id);
}

function positions(
  nodes: readonly PanelNode[],
  links: readonly PanelGraphLink[],
  density: PanelGraphDensity
) {
  const geometry = GEOMETRY[density];
  const graph = new dagre.graphlib.Graph();
  graph.setGraph({
    rankdir: "TB",
    ranksep: geometry.ranksep,
    nodesep: geometry.nodesep,
    marginx: 8,
    marginy: 8,
  });
  graph.setDefaultEdgeLabel(() => ({}));
  // Insert in id order: the same nodes always get the same place, so replay never reshuffles.
  for (const node of [...nodes].sort(byId)) {
    graph.setNode(node.id, { width: geometry.width, height: geometry.height });
  }
  for (const link of links) graph.setEdge(link.from, link.to);
  dagre.layout(graph);
  const bounds = graph.graph();
  return {
    at: (id: string) => graph.node(id) as { x: number; y: number } | undefined,
    width: Math.max(1, bounds.width ?? 0),
    height: Math.max(1, bounds.height ?? 0),
  };
}

/** The density for the measured width: compact over 16 nodes, avatars only when names cannot fit. */
export function panelGraphDensity(
  nodes: readonly PanelNode[],
  edges: readonly PanelEdge[],
  width: number
) {
  if (nodes.length <= PANEL_GRAPH_COMPACT_THRESHOLD) return "regular" as const;
  if (width <= 0) return "compact" as const;
  const laid = positions(nodes, panelGraphLinks(nodes, edges), "compact");
  return width / laid.width < READABLE_ZOOM ? ("avatar" as const) : ("compact" as const);
}

function neighborhood(focusId: string | null, links: readonly PanelGraphLink[]) {
  if (!focusId) return null;
  const nodeIds = new Set([focusId]);
  const linkKeys = new Set<string>();
  for (const link of links) {
    if (link.from !== focusId && link.to !== focusId) continue;
    nodeIds.add(link.from);
    nodeIds.add(link.to);
    linkKeys.add(link.key);
  }
  return { nodeIds, linkKeys };
}

/** Node places of one layout; they do not depend on selection or hover. */
export interface PanelGraphPlacement {
  links: PanelGraphLink[];
  density: PanelGraphDensity;
  places: ReadonlyMap<string, { x: number; y: number }>;
  height: number;
}

/** A top-to-bottom layout of the block's nodes for a read-only canvas. */
export function placePanelGraph(
  nodes: readonly PanelNode[],
  edges: readonly PanelEdge[],
  density: PanelGraphDensity = nodes.length > PANEL_GRAPH_COMPACT_THRESHOLD ? "compact" : "regular"
): PanelGraphPlacement {
  const links = panelGraphLinks(nodes, edges);
  const geometry = GEOMETRY[density];
  const laid = positions(nodes, links, density);
  const places = new Map<string, { x: number; y: number }>();
  nodes.forEach((node, index) => {
    const point = laid.at(node.id);
    places.set(node.id, {
      x: point ? point.x - geometry.width / 2 : 0,
      y: point ? point.y - geometry.height / 2 : index * (geometry.height + geometry.ranksep),
    });
  });
  return { links, density, places, height: Math.round(laid.height) };
}

/**
 * The canvas elements of a placed graph. A hovered or selected node lights its neighbors; a
 * selected edge lights its two ends. Everything else dims.
 */
export function layoutPanelGraph(
  nodes: readonly PanelNode[],
  placement: PanelGraphPlacement,
  selection: PanelGraphSelection
): PanelGraphLayout {
  const { links, density } = placement;
  const focus = neighborhood(selection.hoveredNodeId ?? selection.nodeId, links);
  const selectedLink = links.find(link => link.key === selection.edgeKey) ?? null;

  const flowNodes = nodes.map((node): Node<PanelGraphNodeData> => {
    const dimmed = focus
      ? !focus.nodeIds.has(node.id)
      : selectedLink !== null && node.id !== selectedLink.from && node.id !== selectedLink.to;
    const selected = selection.nodeId === node.id;
    return {
      id: node.id,
      type: "panelNode",
      position: placement.places.get(node.id) ?? { x: 0, y: 0 },
      data: {
        node,
        density,
        dimmed,
        selected,
        showName: density !== "avatar" || selected || selection.hoveredNodeId === node.id,
      },
      draggable: false,
      connectable: false,
    };
  });

  const flowEdges = links.map((link): Edge<PanelGraphEdgeData> => ({
    id: link.key,
    source: link.from,
    target: link.to,
    type: "panelEdge",
    data: {
      link,
      dimmed: focus
        ? !focus.linkKeys.has(link.key)
        : selectedLink !== null && selectedLink.key !== link.key,
      selected: selectedLink?.key === link.key,
    },
  }));

  return {
    nodes: flowNodes,
    edges: flowEdges,
    links,
    compact: density !== "regular",
    density,
    height: placement.height,
  };
}

/** The selection that an attached message sheet opens with: its first one or two mentions. */
export function panelGraphSheetSelection(
  feed: PanelBlock | undefined
): PanelGraphSelection | undefined {
  const [from, to] = feed?.spans?.filter(span => span.type === "mention") ?? [];
  if (!from?.name) return undefined;
  return {
    edgeKey: to?.name ? panelGraphLinkKey(from.name, to.name) : null,
    nodeId: to?.name ? null : from.name,
    hoveredNodeId: null,
  };
}

/** The message count of the sheet's selection: one edge's weight, or every edge of one node. */
export function panelGraphSheetMentionCount(
  feed: PanelBlock,
  links: readonly PanelGraphLink[]
): number {
  const selection = panelGraphSheetSelection(feed);
  if (!selection) return 0;
  const { nodeId, edgeKey } = selection;
  if (edgeKey) return links.find(link => link.key === edgeKey)?.weight ?? 0;
  return links.reduce(
    (count, link) => count + (link.from === nodeId || link.to === nodeId ? link.weight : 0),
    0
  );
}
