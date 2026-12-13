import "@xyflow/react/style.css";

import { DagNodeCard } from "@compozy/ui";
import {
  Background,
  BackgroundVariant,
  BaseEdge,
  getBezierPath,
  Handle,
  Position,
  ReactFlow,
  type EdgeProps,
  type EdgeTypes,
  type NodeProps,
  type NodeTypes,
} from "@xyflow/react";
import { useEffect, useRef, useState, type CSSProperties } from "react";

import { useCanvasTheme } from "../always-on-agents-shared/use-canvas-theme";
import type { SliceDagEdgeData, SliceDagGraph, SliceDagNodeData } from "./slice-dag-layout";

const FLOW_TOKEN_STYLE = {
  "--xy-background-color-default": "var(--color-canvas)",
  "--xy-edge-stroke-default": "var(--color-line-strong)",
  "--xy-edge-stroke-width-default": "1.5",
  "--xy-handle-background-color-default": "var(--color-indicator)",
  "--xy-handle-border-color-default": "var(--color-line)",
} as CSSProperties;

const HANDLE_CLASS = "!size-1.5 !border-line !bg-indicator";

const LAYER_LABEL = {
  backend: "Backend",
  frontend: "Interface",
  docs: "Guide",
} as const;

/** Calm plain node card: status, layer, and readable 13 px title; technical IDs live in the detail card. */
function SliceDagNodeView({ data }: NodeProps) {
  const { slice, status, critical, selected, dimmed, compact } = data as SliceDagNodeData;

  return (
    <div data-slice-node={slice.id}>
      <Handle
        className={HANDLE_CLASS}
        isConnectable={false}
        position={Position.Top}
        type="target"
      />
      <DagNodeCard
        compact={compact}
        critical={critical}
        dimmed={dimmed}
        group={LAYER_LABEL[slice.layer]}
        returns={slice.sendBacks}
        selected={selected}
        status={status}
        title={slice.shortScope}
      />
      <Handle
        className={HANDLE_CLASS}
        isConnectable={false}
        position={Position.Bottom}
        type="source"
      />
    </div>
  );
}

/** Smooth vertical Bezier curve from source bottom handle to target top handle. */
function SliceDagEdgeView({
  id,
  sourceX,
  sourceY,
  targetX,
  targetY,
  sourcePosition,
  targetPosition,
  data,
}: EdgeProps) {
  const edgeData = data as SliceDagEdgeData | undefined;
  const critical = edgeData?.critical === true;
  const highlighted = edgeData?.highlighted === true;
  const dimmed = edgeData?.dimmed === true;
  const [path] = getBezierPath({
    sourceX,
    sourceY,
    targetX,
    targetY,
    sourcePosition,
    targetPosition,
    curvature: 0.32,
  });
  const stroke = highlighted
    ? "var(--color-fg-strong)"
    : critical
      ? "var(--color-fg-2)"
      : dimmed
        ? "var(--color-line-soft)"
        : "var(--color-line-strong)";
  const strokeWidth = highlighted ? 2 : critical ? 1.75 : 1.2;

  return (
    <BaseEdge
      id={id}
      path={path}
      style={{
        stroke,
        strokeWidth,
        strokeDasharray: critical || highlighted ? undefined : "3 3",
      }}
    />
  );
}

const NODE_TYPES: NodeTypes = { sliceNode: SliceDagNodeView };
const EDGE_TYPES: EdgeTypes = { sliceEdge: SliceDagEdgeView };

export interface SliceDagCanvasProps {
  graph: SliceDagGraph;
  layoutKey: string;
  onSelectSlice: (id: string | null) => void;
  onHoverSlice: (id: string | null) => void;
}

const MIN_READABLE_ZOOM = 0.8;

/**
 * Real Dagre React Flow dependency map: fits cleanly inside 390–480 px panels with
 * >= 16 px padding on all sides while growing taller, and enables bounded horizontal pan
 * with a right-edge fade only when the graph is wider than the canvas at readable zoom.
 */
export function SliceDagCanvas({
  graph,
  layoutKey,
  onSelectSlice,
  onHoverSlice,
}: SliceDagCanvasProps) {
  const theme = useCanvasTheme();
  const frameRef = useRef<HTMLElement | null>(null);
  const [canvasWidth, setCanvasWidth] = useState<number | null>(null);

  useEffect(() => {
    const el = frameRef.current;
    if (!el || typeof ResizeObserver === "undefined") return;
    const update = () => setCanvasWidth(Math.round(el.getBoundingClientRect().width));
    update();
    const observer = new ResizeObserver(update);
    observer.observe(el);
    return () => observer.disconnect();
  }, []);

  const pannable =
    canvasWidth !== null
      ? graph.width * MIN_READABLE_ZOOM > canvasWidth - 16
      : graph.needsHorizontalPan;

  return (
    <figure
      aria-label="Parts dependency map"
      className="relative m-0 w-full overflow-hidden rounded-lg border border-line bg-canvas"
      data-pannable={pannable ? "true" : undefined}
      data-slot="spec-slices-dag"
      ref={frameRef}
      style={{ ...FLOW_TOKEN_STYLE, height: graph.height }}
    >
      <ReactFlow
        defaultViewport={pannable ? { x: 2, y: 2, zoom: 0.92 } : undefined}
        edgeTypes={EDGE_TYPES}
        edges={graph.edges}
        edgesReconnectable={false}
        elementsSelectable
        fitView={!pannable}
        fitViewOptions={{ padding: 0.06, minZoom: MIN_READABLE_ZOOM, maxZoom: 1 }}
        forceColorMode={theme}
        key={`${layoutKey}-${pannable ? "pan" : "fit"}`}
        maxZoom={1.2}
        minZoom={MIN_READABLE_ZOOM}
        nodeTypes={NODE_TYPES}
        nodes={graph.nodes}
        nodesConnectable={false}
        nodesDraggable={false}
        onNodeClick={(_event, node) => onSelectSlice(node.id)}
        onNodeMouseEnter={(_event, node) => onHoverSlice(node.id)}
        onNodeMouseLeave={() => onHoverSlice(null)}
        onPaneClick={() => onSelectSlice(null)}
        panOnDrag={pannable}
        panOnScroll={false}
        preventScrolling={false}
        proOptions={{ hideAttribution: true }}
        translateExtent={
          pannable
            ? [
                [-16, -12],
                [graph.width + 24, graph.height + 16],
              ]
            : undefined
        }
        zoomOnDoubleClick={false}
        zoomOnPinch={false}
        zoomOnScroll={false}
      >
        <Background gap={24} size={1} variant={BackgroundVariant.Dots} />
      </ReactFlow>

      {pannable ? (
        <>
          <div
            aria-hidden="true"
            className="pointer-events-none absolute inset-y-0 right-0 z-10 w-12 bg-gradient-to-l from-canvas via-canvas/80 to-transparent"
          />
          <span className="pointer-events-none absolute top-2.5 right-3 z-20 rounded-pill border border-line bg-canvas/90 px-2 py-0.5 text-micro text-muted-foreground">
            Drag to pan
          </span>
        </>
      ) : null}
    </figure>
  );
}
