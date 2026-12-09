/**
 * Pure domain models for S10 Mention Graph (`@dagrejs/dagre` deterministic TB layout,
 * explicit top/bottom handle routing so upward edges never stub below nodes, opposite-side
 * bidirectional edge separation, >16 compact mode with avatar-only fit when names cannot fit,
 * full-panel centered viewport math, and neighborhood isolation).
 */
import dagre from "@dagrejs/dagre";
import type { Edge, Node } from "@xyflow/react";
import type { CSSProperties } from "react";

import type {
  SwarmMember,
  SwarmMentionEdge,
  SwarmMessage,
  SwarmSnapshot,
} from "../model";
import { filterEdgesAtPlayhead, sortParticipantNames } from "./matrix-model";

/** Above 16 live members the graph switches to compact nodes and hides retired nodes by default. */
export const COMPACT_GRAPH_THRESHOLD = 16;

/** Below this zoom floor compact node labels become unreadable; switch to 24 px avatar-only nodes. */
const COMPACT_READABLE_ZOOM = 0.85;
const GRAPH_PAD = 20;

/**
 * XYFlow token bridge copied from `web/src/systems/loops/components/editor/loop-editor-canvas.tsx:39-47`.
 * Resolves canvas, edges, and handles through Compozy semantic tokens in both dark and light themes.
 */
export const FLOW_TOKEN_STYLE = {
  "--xy-background-color-default": "var(--color-canvas)",
  "--xy-edge-stroke-default": "color-mix(in srgb, var(--color-fg) 20%, var(--color-canvas))",
  "--xy-edge-stroke-width-default": "1.5",
  "--xy-handle-background-color-default":
    "color-mix(in srgb, var(--color-fg) 24%, var(--color-canvas))",
  "--xy-handle-border-color-default": "var(--color-line)",
} as CSSProperties;

export interface MentionNodeData extends Record<string, unknown> {
  name: string;
  displayName: string;
  role: "lead" | "member" | "helper" | "operator";
  state: SwarmMember["state"] | "operator";
  retired: boolean;
  totalMentions: number;
  compact: boolean;
  avatarOnly: boolean;
  /** World-unit avatar size (scaled inversely in avatar-only mode so it stays 24 px on screen). */
  avatarSize: number;
  /** True when the node renders its name pill (always for lead; neighborhood on hover/focus in avatar-only). */
  showName: boolean;
  labelScale: number;
  dimmed: boolean;
  selected: boolean;
  reducedMotion: boolean;
  onFocusNode?: (id: string | null) => void;
  onSelectNode?: (id: string) => void;
}

export interface MentionEdgeData extends Record<string, unknown> {
  from: string;
  to: string;
  weight: number;
  messageSeqs: readonly number[];
  /** `0` when unidirectional, `-1` (left) or `+1` (right) relative to canonical top->bottom pair axis. */
  bidirectionalSide: -1 | 0 | 1;
  /** In avatar-only compact mode, chips appear only on the isolated neighborhood. */
  showChip: boolean;
  dimmed: boolean;
  selected: boolean;
}

export type MentionFlowNode = Node<MentionNodeData, "mentionNode">;
export type MentionFlowEdge = Edge<MentionEdgeData, "mentionEdge">;

export interface GraphBounds {
  minX: number;
  maxX: number;
  minY: number;
  maxY: number;
  width: number;
  height: number;
}

export interface GraphViewport {
  x: number;
  y: number;
  zoom: number;
}

export interface MentionGraphLayout {
  nodes: MentionFlowNode[];
  edges: MentionFlowEdge[];
  activeEdges: readonly SwarmMentionEdge[];
  compact: boolean;
  avatarOnly: boolean;
  liveCount: number;
  hiddenRetiredCount: number;
  totalMentions: number;
  bounds: GraphBounds | null;
}

interface DagreResult {
  positions: Map<string, { x: number; y: number }>;
  bounds: GraphBounds;
}

function runDagreLayout({
  nodeIds,
  edges,
  nodeWidth,
  nodeHeight,
  nodesep,
  ranksep,
}: {
  nodeIds: readonly string[];
  edges: readonly SwarmMentionEdge[];
  nodeWidth: number;
  nodeHeight: number;
  nodesep: number;
  ranksep: number;
}): DagreResult {
  const graph = new dagre.graphlib.Graph();
  graph.setGraph({ rankdir: "TB", ranksep, nodesep, marginx: 8, marginy: 8 });
  graph.setDefaultEdgeLabel(() => ({}));
  for (const id of nodeIds) graph.setNode(id, { width: nodeWidth, height: nodeHeight });
  for (const edge of edges) graph.setEdge(edge.from, edge.to);
  dagre.layout(graph);

  const positions = new Map<string, { x: number; y: number }>();
  let minX = Number.POSITIVE_INFINITY;
  let maxX = Number.NEGATIVE_INFINITY;
  let minY = Number.POSITIVE_INFINITY;
  let maxY = Number.NEGATIVE_INFINITY;

  for (const id of nodeIds) {
    const laid = graph.node(id);
    const x = (laid?.x ?? 0) - nodeWidth / 2;
    const y = (laid?.y ?? 0) - nodeHeight / 2;
    positions.set(id, { x, y });
    if (x < minX) minX = x;
    if (x + nodeWidth > maxX) maxX = x + nodeWidth;
    if (y < minY) minY = y;
    if (y + nodeHeight > maxY) maxY = y + nodeHeight;
  }

  return {
    positions,
    bounds: {
      minX,
      maxX,
      minY,
      maxY,
      width: Math.max(1, maxX - minX),
      height: Math.max(1, maxY - minY),
    },
  };
}

/**
 * Fits the entire graph inside the full-height canvas with uniform padding and zero clipped nodes,
 * centered cleanly on both axes when smaller than the canvas.
 */
export function computeGraphViewport({
  bounds,
  viewportWidth,
  viewportHeight,
  avatarOnly,
}: {
  bounds: GraphBounds | null;
  viewportWidth: number;
  viewportHeight: number;
  avatarOnly: boolean;
}): GraphViewport {
  if (!bounds || viewportWidth <= 0 || viewportHeight <= 0) {
    return { x: 0, y: 0, zoom: 1 };
  }
  const padX = GRAPH_PAD;
  const padTop = GRAPH_PAD;
  const padBottom = avatarOnly ? GRAPH_PAD + 18 : GRAPH_PAD;
  const usableW = Math.max(80, viewportWidth - padX * 2);
  const usableH = Math.max(80, viewportHeight - padTop - padBottom);
  const maxZoom = viewportWidth >= 640 ? 1.15 : 1;
  const zoom = Math.min(
    maxZoom,
    usableW / Math.max(1, bounds.width),
    usableH / Math.max(1, bounds.height)
  );
  const cx = (bounds.minX + bounds.maxX) / 2;
  const scaledH = bounds.height * zoom;
  const freeY = viewportHeight - padBottom - scaledH;
  const topOffset = Math.max(padTop, freeY / 2);

  return {
    x: viewportWidth / 2 - cx * zoom,
    y: topOffset - bounds.minY * zoom,
    zoom,
  };
}

/**
 * Builds deterministic XYFlow nodes and edges using `@dagrejs/dagre` (`TB`).
 * Downward edges connect `source-bottom -> target-top`; upward edges connect
 * `source-top -> target-bottom` so no curve ever loops behind or exits beneath a bottom node.
 */
export function buildMentionGraphLayout({
  swarm,
  edges,
  messages,
  playheadMs,
  showRetired,
  focusedNodeId,
  selectedEdgeId,
  reducedMotion,
  viewportWidth = 480,
  onFocusNode,
  onSelectNode,
}: {
  swarm: SwarmSnapshot;
  edges: readonly SwarmMentionEdge[];
  messages: readonly SwarmMessage[];
  playheadMs: number;
  showRetired: boolean;
  focusedNodeId: string | null;
  selectedEdgeId: string | null;
  reducedMotion: boolean;
  viewportWidth?: number;
  onFocusNode?: (id: string | null) => void;
  onSelectNode?: (id: string) => void;
}): MentionGraphLayout {
  const msgTimeBySeq = new Map(messages.map(msg => [msg.seq, Date.parse(msg.time)]));
  const memberByName = new Map<string, SwarmMember>([[swarm.lead.name, swarm.lead]]);
  const visibleNames = new Set<string>([swarm.lead.name, "operator"]);
  let liveCount = 0;
  let retiredCount = 0;
  for (const member of swarm.members) {
    memberByName.set(member.name, member);
    if (member.retired) {
      retiredCount += 1;
      if (showRetired) visibleNames.add(member.name);
    } else {
      liveCount += 1;
      visibleNames.add(member.name);
    }
  }
  const compact = liveCount > COMPACT_GRAPH_THRESHOLD;

  const activeEdges = filterEdgesAtPlayhead(edges, msgTimeBySeq, playheadMs, visibleNames);
  const hiddenRetiredCount = showRetired ? 0 : retiredCount;
  if (activeEdges.length === 0) {
    return {
      nodes: [],
      edges: [],
      activeEdges: [],
      compact,
      avatarOnly: false,
      liveCount,
      hiddenRetiredCount,
      totalMentions: 0,
      bounds: null,
    };
  }

  const participatingNames = new Set<string>();
  const mentionTotals = new Map<string, number>();
  const directedKeys = new Set<string>();
  for (const edge of activeEdges) {
    participatingNames.add(edge.from);
    participatingNames.add(edge.to);
    mentionTotals.set(edge.from, (mentionTotals.get(edge.from) ?? 0) + edge.weight);
    mentionTotals.set(edge.to, (mentionTotals.get(edge.to) ?? 0) + edge.weight);
    directedKeys.add(`${edge.from}->${edge.to}`);
  }

  const litNodes = new Set<string>();
  const litEdges = new Set<string>();
  const selectedEdgeObj = selectedEdgeId
    ? activeEdges.find(edge => edge.id === selectedEdgeId)
    : undefined;

  if (selectedEdgeObj) {
    litNodes.add(selectedEdgeObj.from);
    litNodes.add(selectedEdgeObj.to);
    litEdges.add(selectedEdgeObj.id);
  } else if (focusedNodeId && participatingNames.has(focusedNodeId)) {
    litNodes.add(focusedNodeId);
    for (const edge of activeEdges) {
      if (edge.from === focusedNodeId || edge.to === focusedNodeId) {
        litNodes.add(edge.from);
        litNodes.add(edge.to);
        litEdges.add(edge.id);
      }
    }
  }
  const hasIsolation = litNodes.size > 0;

  const nodeIds = sortParticipantNames(participatingNames);
  const usableW = Math.max(120, viewportWidth - GRAPH_PAD * 2);

  // Compact named tile is 60x48 so wide panels (~760 px) fit all 18 names; narrow panels (~420 px)
  // drop below COMPACT_READABLE_ZOOM and switch cleanly to 24 px-on-screen avatar-only nodes.
  let laid = runDagreLayout({
    nodeIds,
    edges: activeEdges,
    nodeWidth: compact ? 60 : 98,
    nodeHeight: compact ? 48 : 40,
    nodesep: compact ? 6 : 12,
    ranksep: compact ? 44 : 52,
  });

  const avatarOnly = compact && usableW / laid.bounds.width < COMPACT_READABLE_ZOOM;
  if (avatarOnly) {
    laid = runDagreLayout({
      nodeIds,
      edges: activeEdges,
      nodeWidth: 32,
      nodeHeight: 32,
      nodesep: 8,
      ranksep: 44,
    });
  }

  const estZoom = Math.min(1, Math.max(0.45, usableW / Math.max(1, laid.bounds.width)));
  const avatarWorldSize = avatarOnly
    ? Math.max(24, Math.min(36, Math.round(24 / estZoom)))
    : compact
      ? 24
      : 20;
  const labelScale = avatarOnly ? Math.min(1.25, 1 / Math.max(0.5, estZoom)) : 1;

  const flowNodes: MentionFlowNode[] = nodeIds.map(id => {
    const pos = laid.positions.get(id) ?? { x: 0, y: 0 };
    const member = memberByName.get(id);
    const isOperator = id === "operator";
    const isLead = id === swarm.lead.name;
    const inNeighborhood = hasIsolation && litNodes.has(id);
    return {
      id,
      type: "mentionNode",
      draggable: false,
      connectable: false,
      position: pos,
      data: {
        name: id,
        displayName: isOperator ? "You" : id,
        role: isOperator ? "operator" : (member?.role ?? "member"),
        state: isOperator ? "operator" : (member?.state ?? "standing_by"),
        retired: member?.retired ?? false,
        totalMentions: mentionTotals.get(id) ?? 0,
        compact,
        avatarOnly,
        avatarSize: avatarWorldSize,
        showName: !avatarOnly || isLead || inNeighborhood,
        labelScale,
        dimmed: hasIsolation && !inNeighborhood,
        selected: focusedNodeId === id,
        reducedMotion,
        onFocusNode,
        onSelectNode,
      },
    };
  });

  const flowEdges: MentionFlowEdge[] = activeEdges.map(edge => {
    const fromPos = laid.positions.get(edge.from);
    const toPos = laid.positions.get(edge.to);
    const isUpward = (fromPos?.y ?? 0) > (toPos?.y ?? 0);
    const hasReverse = directedKeys.has(`${edge.to}->${edge.from}`);
    const bidirectionalSide: -1 | 0 | 1 = hasReverse ? (isUpward ? 1 : -1) : 0;
    const isSelected = selectedEdgeId === edge.id;
    const inNeighborhood = hasIsolation && litEdges.has(edge.id);
    return {
      id: edge.id,
      source: edge.from,
      target: edge.to,
      sourceHandle: isUpward ? "source-top" : "source-bottom",
      targetHandle: isUpward ? "target-bottom" : "target-top",
      type: "mentionEdge",
      selected: isSelected,
      data: {
        from: edge.from,
        to: edge.to,
        weight: edge.weight,
        messageSeqs: edge.messageSeqs,
        bidirectionalSide,
        showChip: !avatarOnly || inNeighborhood,
        dimmed: hasIsolation && !inNeighborhood,
        selected: isSelected,
      },
    };
  });

  const totalMentions = activeEdges.reduce((sum, edge) => sum + edge.weight, 0);
  return {
    nodes: flowNodes,
    edges: flowEdges,
    activeEdges,
    compact,
    avatarOnly,
    liveCount,
    hiddenRetiredCount,
    totalMentions,
    bounds: laid.bounds,
  };
}
