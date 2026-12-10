import dagre from "@dagrejs/dagre";
import type { DagNodeStatus } from "@compozy/ui";
import type { Edge, Node } from "@xyflow/react";

import type { PanelBlock, PanelEdge, PanelNode } from "../types";
import { panelShortName } from "./panel-format";
import { spanStatus } from "./panel-viz-status";

export interface PanelDagNodeData extends Record<string, unknown> {
  node: PanelNode;
  status: DagNodeStatus;
  critical: boolean;
  selected: boolean;
  dimmed: boolean;
  compact: boolean;
  /** Card width in pixels, sized from the shown name. */
  width: number;
}

export interface PanelDagEdgeData extends Record<string, unknown> {
  critical: boolean;
  highlighted: boolean;
  dimmed: boolean;
}

export interface PanelDagLayout {
  nodes: Node<PanelDagNodeData>[];
  edges: Edge<PanelDagEdgeData>[];
  width: number;
  height: number;
  compact: boolean;
}

/** The dependency map of one `dag` block: its known nodes, their links and the critical chain. */
export interface PanelDagModel {
  nodes: PanelNode[];
  links: { from: string; to: string; critical: boolean }[];
  critical: ReadonlySet<string>;
  groups: string[];
}

const NODE_MIN_W = 96;
const NODE_MAX_W = 176;
/** Card padding and border, plus a little air after the text. */
const NODE_CHROME_PX = 26;
const TITLE_CHAR_PX = 7.2;
const GROUP_CHAR_PX = 6.4;
/** The status glyph and its gap before the group word. */
const GROUP_LEAD_PX = 18;
const RETURNS_BADGE_PX = 30;
const NODE_SEP = 12;
const EDGE_SEP = 12;
const MARGIN_X = 16;
const MARGIN_Y = 16;
/** Above this many nodes the map uses the compact card. */
export const PANEL_DAG_COMPACT_THRESHOLD = 12;

/**
 * The longest dependency chain, counted in nodes. Ties keep the first node in wire order, so the
 * same tree always marks the same chain.
 */
function longestChain(nodes: readonly PanelNode[], links: PanelDagModel["links"]): Set<string> {
  const parents = new Map<string, string[]>();
  for (const link of links) parents.set(link.to, [...(parents.get(link.to) ?? []), link.from]);
  const depth = new Map<string, number>();
  const best = new Map<string, string | null>();
  const visit = (id: string, stack: Set<string>): number => {
    const cached = depth.get(id);
    if (cached !== undefined) return cached;
    if (stack.has(id)) return 0;
    stack.add(id);
    let deepest = 0;
    let pick: string | null = null;
    for (const parent of parents.get(id) ?? []) {
      const value = visit(parent, stack);
      if (value > deepest) {
        deepest = value;
        pick = parent;
      }
    }
    stack.delete(id);
    depth.set(id, deepest + 1);
    best.set(id, pick);
    return deepest + 1;
  };
  let tip: string | null = null;
  let max = 0;
  for (const node of nodes) {
    const value = visit(node.id, new Set());
    if (value > max) {
      max = value;
      tip = node.id;
    }
  }
  const chain = new Set<string>();
  for (let hops = 0; tip && hops < nodes.length; hops += 1) {
    chain.add(tip);
    tip = best.get(tip) ?? null;
  }
  return chain;
}

/**
 * The block's nodes and links between known nodes. The program marks the critical chain with
 * `critical` on nodes or edges; without any mark the host takes the longest chain.
 */
export function panelDagModel(block: PanelBlock): PanelDagModel {
  const nodes = block.nodes ?? [];
  const known = new Set(nodes.map(node => node.id));
  const seen = new Set<string>();
  const links: PanelDagModel["links"] = [];
  for (const edge of block.edges ?? ([] as PanelEdge[])) {
    const key = `${edge.from}→${edge.to}`;
    if (!known.has(edge.from) || !known.has(edge.to) || edge.from === edge.to || seen.has(key)) {
      continue;
    }
    seen.add(key);
    links.push({ from: edge.from, to: edge.to, critical: edge.critical === true });
  }
  const marked = new Set<string>();
  for (const node of nodes) if (node.critical) marked.add(node.id);
  for (const link of links) {
    if (!link.critical) continue;
    marked.add(link.from);
    marked.add(link.to);
  }
  const critical = marked.size > 0 ? marked : longestChain(nodes, links);
  const groups = new Set<string>();
  for (const node of nodes) if (node.group) groups.add(node.group);
  return { nodes, links, critical, groups: [...groups] };
}

/** The upstream and downstream cone of `focusId`, or null without a focus. */
function cone(links: PanelDagModel["links"], focusId: string | null): Set<string> | null {
  if (!focusId) return null;
  const keep = new Set([focusId]);
  for (const [from, to] of [
    ["to", "from"],
    ["from", "to"],
  ] as const) {
    const queue = [focusId];
    while (queue.length > 0) {
      const current = queue.pop();
      for (const link of links) {
        if (link[from] !== current || keep.has(link[to])) continue;
        keep.add(link[to]);
        queue.push(link[to]);
      }
    }
  }
  return keep;
}

/**
 * The card width for one node, from its shown name and group: short names keep a small card,
 * long ones grow up to a cap and end with an ellipsis.
 */
export function panelDagNodeWidth(node: PanelNode): number {
  const titlePx =
    panelShortName(node).length * TITLE_CHAR_PX + ((node.badge ?? 0) > 0 ? RETURNS_BADGE_PX : 0);
  const groupPx = node.group ? GROUP_LEAD_PX + node.group.length * GROUP_CHAR_PX : 0;
  const width = NODE_CHROME_PX + Math.max(titlePx, groupPx);
  return Math.round(Math.min(NODE_MAX_W, Math.max(NODE_MIN_W, width)));
}

/**
 * A top-to-bottom Dagre layout of the visible nodes, each card sized to its name. Parallel work
 * stays side by side; a hovered or selected node lights its cone and dims the rest.
 */
export function layoutPanelDag(
  model: PanelDagModel,
  visible: readonly PanelNode[],
  selectedId: string | null,
  hoveredId: string | null
): PanelDagLayout {
  const compact = visible.length > PANEL_DAG_COMPACT_THRESHOLD;
  const nodeH = compact ? 52 : 56;
  const ids = new Set(visible.map(node => node.id));
  const links = model.links.filter(link => ids.has(link.from) && ids.has(link.to));
  const connected = cone(links, hoveredId ?? selectedId);

  const graph = new dagre.graphlib.Graph();
  graph.setDefaultEdgeLabel(() => ({}));
  graph.setGraph({
    rankdir: "TB",
    nodesep: NODE_SEP,
    edgesep: EDGE_SEP,
    ranksep: compact ? 38 : 42,
    marginx: MARGIN_X,
    marginy: MARGIN_Y,
  });
  const widths = new Map(visible.map(node => [node.id, panelDagNodeWidth(node)]));
  for (const node of visible) {
    graph.setNode(node.id, { width: widths.get(node.id) ?? NODE_MIN_W, height: nodeH });
  }
  for (const link of links) graph.setEdge(link.from, link.to);
  if (visible.length > 0) dagre.layout(graph);

  let right = MARGIN_X * 2;
  let bottom = MARGIN_Y * 2;
  const nodes = visible.map((node): Node<PanelDagNodeData> => {
    const point = graph.node(node.id) as { x: number; y: number } | undefined;
    const width = widths.get(node.id) ?? NODE_MIN_W;
    const x = point ? Math.round(point.x - width / 2) : MARGIN_X;
    const y = point ? Math.round(point.y - nodeH / 2) : MARGIN_Y;
    right = Math.max(right, x + width + MARGIN_X);
    bottom = Math.max(bottom, y + nodeH + MARGIN_Y);
    return {
      id: node.id,
      type: "panelDagNode",
      position: { x, y },
      draggable: false,
      connectable: false,
      data: {
        node,
        status: spanStatus(node.status),
        critical: model.critical.has(node.id),
        selected: selectedId === node.id,
        dimmed: connected !== null && !connected.has(node.id),
        compact,
        width,
      },
    };
  });

  const edges = links.map((link): Edge<PanelDagEdgeData> => {
    const highlighted = connected !== null && connected.has(link.from) && connected.has(link.to);
    return {
      id: `${link.from}->${link.to}`,
      source: link.from,
      target: link.to,
      type: "panelDagEdge",
      data: {
        critical: model.critical.has(link.from) && model.critical.has(link.to),
        highlighted,
        dimmed: connected !== null && !highlighted,
      },
    };
  });

  const bounds = graph.graph();
  return {
    nodes,
    edges,
    width: Math.max(right, Math.ceil(bounds.width ?? 0)),
    height: Math.max(260, bottom, Math.ceil(bounds.height ?? 0)) + 20,
    compact,
  };
}
