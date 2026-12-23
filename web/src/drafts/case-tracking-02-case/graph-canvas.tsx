/** The read-only canvas. It always fits its width, so nobody pans or zooms to find an agent. */
import * as m from "@compozy/i18n/messages/cases";
import { useLocale } from "@compozy/i18n/react";
import "@xyflow/react/style.css";
import {
  Background,
  BackgroundVariant,
  MarkerType,
  ReactFlow,
  type Edge,
  type EdgeTypes,
  type Node,
  type NodeTypes,
} from "@xyflow/react";
import { useId, useState, type CSSProperties, type KeyboardEvent } from "react";

import type { Case } from "../case-tracking-shared/model";
import {
  CaseEdgeView,
  CaseNodeView,
  LooseEndView,
  type CaseEdgeData,
  type CaseNodeData,
} from "./graph-elements";
import { bendsOf, looseEndsOf, placeGraph, type GraphPlacement } from "./graph-layout";
import { edgeLabel, headOutcomes, nodeLabel } from "./graph-text";

// The token mapping of the Swarm graph. A prototype cannot read the theme hook, which reaches the
// network layer, so every color here is a token and follows the theme by itself.
const FLOW_TOKENS = {
  "--xy-background-color-default": "var(--color-canvas)",
  "--xy-background-pattern-dots-color-default": "var(--color-line-strong)",
  "--xy-edge-stroke-default": "color-mix(in srgb, var(--color-fg) 20%, var(--color-canvas))",
} as CSSProperties;

const PADDING = 14;

const NODE_TYPES: NodeTypes = { caseNode: CaseNodeView, looseEnd: LooseEndView };
const EDGE_TYPES: EdgeTypes = { caseEdge: CaseEdgeView };

const isLoose = (id: string) => id.startsWith("loose-");

/** A hovered or selected agent lights its own connections. A selected connection lights its ends. */
function focusOf(data: Case, focus: string | null) {
  if (!focus) return null;
  const edges = data.graph.edges.filter(
    edge => edge.id === focus || edge.from === focus || edge.to === focus
  );
  return {
    edges: new Set(edges.map(edge => edge.id)),
    nodes: new Set([focus, ...edges.flatMap(edge => [edge.from, edge.to])]),
  };
}

function strokeOf(main: boolean, lit: boolean, dimmed: boolean) {
  if (lit) return "var(--color-brand-strong)";
  if (dimmed) return "var(--color-line)";
  return main ? "var(--color-fg-2)" : "var(--color-subtle)";
}

function elementsOf(
  data: Case,
  placement: GraphPlacement,
  picked: string | null,
  hovered: string | null,
  locale: ReturnType<typeof useLocale>
) {
  const focus = focusOf(data, hovered ?? picked);
  const vertical = placement.direction === "TB";
  const bend = bendsOf(placement);
  const marker = (color: string) => ({
    type: MarkerType.ArrowClosed,
    markerUnits: "userSpaceOnUse",
    width: 11,
    height: 11,
    color,
  });
  const nodes = data.graph.nodes.flatMap((node): Node<CaseNodeData>[] => {
    const box = placement.at.get(node.id);
    if (!box) return [];
    const selected = picked === node.id;
    return [
      {
        id: node.id,
        type: "caseNode",
        position: { x: box.x, y: box.y },
        ariaRole: "button",
        ariaLabel: nodeLabel(data, node, locale),
        className: "rounded-md focus-visible:shadow-focus-ring!",
        domAttributes: { "aria-pressed": selected },
        data: {
          data,
          node,
          density: placement.density,
          vertical,
          width: box.width,
          height: box.height,
          selected,
          dimmed: focus !== null && !focus.nodes.has(node.id),
        },
      },
    ];
  });
  const edges = data.graph.edges.map((edge): Edge<CaseEdgeData> => {
    const lit = focus?.edges.has(edge.id) === true;
    const dimmed = focus !== null && !lit;
    const stroke = strokeOf(edge.on_main_path, lit, dimmed);
    const selected = picked === edge.id;
    return {
      id: edge.id,
      source: edge.from,
      target: edge.to,
      type: "caseEdge",
      ariaRole: "button",
      ariaLabel: edgeLabel(data, edge, locale),
      className: "focus-visible:[&>path:first-child]:stroke-ring!",
      domAttributes: { "aria-pressed": selected },
      markerEnd: marker(stroke),
      data: {
        evidence: edge.evidence,
        weight: edge.count > 1 ? edge.count : undefined,
        main: edge.on_main_path,
        dimmed,
        selected: lit,
        stroke,
        vertical,
        bend: bend(edge.from),
      },
    };
  });
  const loose = looseEndsOf(data.graph.nodes);
  return {
    nodes: [
      ...nodes,
      ...loose.map(({ id }) => ({
        id,
        type: "looseEnd",
        position: { x: placement.at.get(id)?.x ?? 0, y: placement.at.get(id)?.y ?? 0 },
        focusable: false,
        selectable: false,
        data: { vertical },
      })),
    ],
    edges: [
      ...edges,
      ...loose.map(({ id, to }) => ({
        id: `${id}-line`,
        source: id,
        target: to,
        type: "caseEdge",
        focusable: false,
        selectable: false,
        data: {
          evidence: "unknown",
          main: false,
          dimmed: false,
          selected: false,
          stroke: "var(--color-subtle)",
          vertical,
          bend: 0,
        } satisfies CaseEdgeData,
      })),
    ],
  };
}

export function GraphCanvas({
  data,
  width,
  scale,
  picked,
  onPick,
}: {
  data: Case;
  width: number;
  scale: number;
  picked: string | null;
  onPick: (id: string | null) => void;
}) {
  const locale = useLocale();
  const canvasId = useId();
  const [hovered, setHovered] = useState<string | null>(null);
  const { nodes: agents, edges: requests } = data.graph;
  const extraLines = new Map(
    agents.map(node => [
      node.id,
      (node.role ? 1 : 0) + (headOutcomes(data, node).length > 0 ? 1 : 0),
    ])
  );
  const placement = placeGraph(agents, requests, width - PADDING * 2, scale, extraLines);
  const { nodes, edges } = elementsOf(data, placement, picked, hovered, locale);
  const height = Math.max(150, placement.height * placement.zoom + PADDING * 2);

  // The default keyboard selection of React Flow does not call its click handlers.
  const onKeyDownCapture = (event: KeyboardEvent<HTMLElement>) => {
    if (event.key !== "Enter" && event.key !== " ") return;
    const id = event.target instanceof Element ? event.target.getAttribute("data-id") : null;
    if (!id || isLoose(id)) return;
    onPick(picked === id ? null : id);
    event.preventDefault();
    event.stopPropagation();
  };
  return (
    <figure
      aria-label={m.cases_graph_label({}, { locale })}
      className="relative m-0 w-full overflow-hidden border-y border-line-soft bg-canvas"
      data-density={placement.density}
      onKeyDownCapture={onKeyDownCapture}
      style={{ ...FLOW_TOKENS, height }}
    >
      <ReactFlow
        deleteKeyCode={null}
        edgeTypes={EDGE_TYPES}
        edges={edges}
        edgesReconnectable={false}
        fitView
        fitViewOptions={{ padding: PADDING, maxZoom: 1, minZoom: 0.1 }}
        id={canvasId}
        key={`${placement.density}-${placement.direction}-${Math.round(width)}-${nodes.length}`}
        maxZoom={1}
        minZoom={0.1}
        nodeTypes={NODE_TYPES}
        nodes={nodes}
        nodesConnectable={false}
        nodesDraggable={false}
        onEdgeClick={(_event, edge) => (isLoose(edge.id) ? null : onPick(edge.id))}
        onNodeClick={(_event, node) => (isLoose(node.id) ? null : onPick(node.id))}
        onNodeMouseEnter={(_event, node) => setHovered(isLoose(node.id) ? null : node.id)}
        onNodeMouseLeave={() => setHovered(null)}
        onPaneClick={() => onPick(null)}
        panOnDrag={false}
        panOnScroll={false}
        preventScrolling={false}
        proOptions={{ hideAttribution: true }}
        zoomOnDoubleClick={false}
        zoomOnPinch={false}
        zoomOnScroll={false}
      >
        <Background gap={22} size={1} variant={BackgroundVariant.Dots} />
      </ReactFlow>
    </figure>
  );
}
