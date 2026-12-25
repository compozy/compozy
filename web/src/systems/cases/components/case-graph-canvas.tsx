/** The canvas of the case graph. It always fits its width, so nobody pans or zooms to find an agent. */
import * as m from "@compozy/i18n/messages/cases";
import { useLocale } from "@compozy/i18n/react";
import { MarkerType, type Edge, type EdgeTypes, type Node, type NodeTypes } from "@xyflow/react";
import { useState } from "react";

import { GraphCanvas } from "@/systems/session-panels";

import { edgeLabel, headOutcomes, nodeLabel } from "../lib/case-graph";
import { bendsOf, looseEndsOf, placeGraph, type GraphPlacement } from "../lib/case-graph-layout";
import { evidenceOf, type Case } from "../types";
import {
  CaseEdgeView,
  CaseNodeView,
  LooseEndView,
  type CaseEdgeData,
  type CaseNodeData,
} from "./case-graph-elements";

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
        evidence: evidenceOf(edge.evidence),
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

export function CaseGraphCanvas({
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
  const [hovered, setHovered] = useState<string | null>(null);
  const { nodes: agents, edges: requests } = data.graph;
  const extraLines = new Map(
    agents.map(node => [
      node.id,
      (node.role ? 1 : 0) +
        (node.operator_requests + node.self_requests > 0 ? 1 : 0) +
        (headOutcomes(node).length > 0 ? 1 : 0),
    ])
  );
  const placement = placeGraph(agents, requests, width - PADDING * 2, scale, extraLines);
  const { nodes, edges } = elementsOf(data, placement, picked, hovered, locale);
  const pick = (id: string) => {
    if (!isLoose(id)) onPick(picked === id ? null : id);
  };

  return (
    <GraphCanvas
      // The canvas refits on a width change by itself; a remount would drop focus and hover.
      key={`${placement.density}-${placement.direction}-${nodes.length}`}
      label={m.cases_graph_label({}, { locale })}
      nodes={nodes}
      edges={edges}
      nodeTypes={NODE_TYPES}
      edgeTypes={EDGE_TYPES}
      height={Math.max(150, placement.height * placement.zoom + PADDING * 2)}
      fitViewOptions={{ padding: PADDING, maxZoom: 1, minZoom: 0.1 }}
      minZoom={0.1}
      maxZoom={1}
      still
      canvasWidth={width}
      dataSlot="case-graph-canvas"
      onSelectNode={pick}
      onSelectEdge={pick}
      onHoverNode={id => setHovered(id && !isLoose(id) ? id : null)}
      onClear={() => onPick(null)}
    />
  );
}
