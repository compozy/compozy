/** The React Flow canvas: read-only, keyboard reachable, and panned only when it does not fit. */
import "@xyflow/react/style.css";

import {
  Background,
  BackgroundVariant,
  ReactFlow,
  type Edge,
  type EdgeTypes,
  type Node,
  type NodeTypes,
} from "@xyflow/react";
import type { CSSProperties } from "react";

import { useMeasure } from "@compozy/ui";

import { useCanvasTheme } from "../always-on-agents-shared/use-canvas-theme";
import { plural } from "../case-tracking-shared/labels";
import type { Case } from "../case-tracking-shared/model";
import { looseEnds } from "../case-tracking-shared/selectors";
import type { CaseViewModel } from "../case-tracking-shared/use-case-view";
import { MapEdge, type MapEdgeData } from "./map-edge";
import { buildMap, type MapLayout, type MapNodeSpec } from "./map-layout";
import { MapNode, type MapNodeData } from "./map-node";

const FLOW_STYLE = {
  "--xy-background-color-default": "var(--color-canvas)",
  "--xy-edge-stroke-default": "var(--color-line-strong)",
} as CSSProperties;

const NODE_TYPES: NodeTypes = { run: MapNode };
const EDGE_TYPES: EdgeTypes = { link: MapEdge };
/** Below this zoom the 13 px titles stop reading, so the map pans instead. */
const MIN_ZOOM = 0.85;

function sides(layout: MapLayout, from: string, to: string) {
  const a = layout.nodes.find(node => node.id === from);
  const b = layout.nodes.find(node => node.id === to);
  if (!a || !b) return {};
  if (a.x === b.x) {
    return b.y > a.y
      ? { sourceHandle: "bottom-out", targetHandle: "top-in" }
      : { sourceHandle: "top-out", targetHandle: "bottom-in" };
  }
  return a.x < b.x
    ? { sourceHandle: "right-out", targetHandle: "left-in" }
    : { sourceHandle: "left-out", targetHandle: "right-in" };
}

/** The origin and the outcome have no run, so they name what came in and what went out. */
function captionOf(data: Case, spec: MapNodeSpec): string | undefined {
  if (spec.kind !== "stop") return undefined;
  if (spec.stop.step.kind === "outcome") return data.outcome?.label;
  if (spec.stop.step.kind !== "origin") return undefined;
  const { signals } = data.origin;
  return signals.length === 1 ? signals[0]?.title : plural(signals.length, "signal", "signals");
}

export function CaseMap({ model }: { model: CaseViewModel }) {
  const { data, view, openGroups, selectedId } = model;
  const theme = useCanvasTheme();
  const [ref, bounds] = useMeasure<HTMLElement>();
  const allOpen = view === "all" ? new Set(data.main_path) : openGroups;
  const loose = new Set(looseEnds(data).map(end => end.attemptId));
  const layout = buildMap(data, allOpen);
  const pannable = bounds.width > 0 && layout.width * MIN_ZOOM > bounds.width;
  const zoom = pannable ? 1 : Math.min(1, bounds.width / layout.width);
  const viewport = {
    x: pannable ? 0 : (bounds.width - layout.width * zoom) / 2,
    y: (layout.height + 24 - layout.height * zoom) / 2,
    zoom,
  };
  const nodes: Node<MapNodeData>[] = layout.nodes.map(spec => ({
    id: spec.id,
    type: "run",
    position: { x: spec.x, y: spec.y },
    data: {
      spec,
      caption: captionOf(data, spec),
      selected:
        selectedId !== null &&
        (spec.id === selectedId || (spec.kind === "stop" && spec.stop.attempt?.id === selectedId)),
      open: spec.kind === "stop" && openGroups.has(spec.stop.step.id) && view === "path",
      loose: spec.kind === "run" && loose.has(spec.attempt.id),
      onSelect: () => {
        if (spec.kind === "run") model.select(spec.attempt.id);
        else if (spec.kind === "stop") model.select(spec.stop.attempt?.id ?? null);
        else model.toggleGroup(spec.stop.step.id);
      },
      onFold: () => spec.kind !== "run" && model.toggleGroup(spec.stop.step.id),
    },
  }));
  const edges: Edge<MapEdgeData>[] = layout.edges.map(edge => ({
    id: edge.id,
    type: "link",
    source: edge.from,
    target: edge.to,
    data: { evidence: edge.evidence, main: edge.main, label: edge.label },
    ...sides(layout, edge.from, edge.to),
  }));
  return (
    <figure
      aria-label="Map of this case"
      className="relative m-0 w-full overflow-hidden rounded-lg border border-line bg-canvas"
      ref={ref}
      style={{ ...FLOW_STYLE, height: layout.height + 24 }}
    >
      {bounds.width > 0 ? (
        <ReactFlow
          forceColorMode={theme}
          defaultViewport={viewport}
          edgeTypes={EDGE_TYPES}
          edges={edges}
          edgesFocusable={false}
          key={`${layout.nodes.length}-${layout.height}-${Math.round(bounds.width)}`}
          maxZoom={1}
          minZoom={MIN_ZOOM}
          nodeTypes={NODE_TYPES}
          nodes={nodes}
          nodesConnectable={false}
          nodesDraggable={false}
          nodesFocusable={false}
          panOnDrag={pannable}
          panOnScroll={false}
          preventScrolling={false}
          proOptions={{ hideAttribution: true }}
          zoomOnDoubleClick={false}
          zoomOnPinch={false}
          zoomOnScroll={false}
        >
          <Background gap={24} size={1} variant={BackgroundVariant.Dots} />
        </ReactFlow>
      ) : null}
    </figure>
  );
}
