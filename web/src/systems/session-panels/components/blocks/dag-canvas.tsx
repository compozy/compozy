import * as m from "@compozy/i18n/messages/panels";
import { useLocale } from "@compozy/i18n/react";
import "@xyflow/react/style.css";

import { DagNodeCard, useMeasure } from "@compozy/ui";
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
import type { CSSProperties } from "react";

import { useThemePreference } from "@/systems/theme";

import { panelShortName } from "../../lib/panel-format";

import type {
  PanelDagEdgeData,
  PanelDagLayout,
  PanelDagNodeData,
} from "../../lib/panel-dag-layout";

const FLOW_TOKEN_STYLE = {
  "--xy-background-color-default": "var(--color-canvas)",
  "--xy-edge-stroke-default": "var(--color-line-strong)",
  "--xy-edge-stroke-width-default": "1.5",
  "--xy-handle-background-color-default": "var(--color-indicator)",
  "--xy-handle-border-color-default": "var(--color-line)",
} as CSSProperties;

const HANDLE_CLASS = "!size-1.5 !border-line !bg-indicator";
/** Below this zoom node titles stop reading at 13 px, so the map pans instead of shrinking. */
const MIN_READABLE_ZOOM = 0.8;

/**
 * One node: a calm card with status, group and its short name; the full name shows in the
 * tooltip and the detail card, and ids live in the detail card.
 */
function PanelDagNodeView({ data }: NodeProps) {
  const { node, status, critical, selected, dimmed, compact, width } = data as PanelDagNodeData;
  return (
    <div data-dag-node={node.id}>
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
        fullTitle={node.title}
        group={node.group}
        meta={node.meta}
        returns={node.badge ?? undefined}
        selected={selected}
        status={status}
        title={panelShortName(node)}
        width={width}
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

/** A vertical Bezier from the source's bottom to the target's top; the chain draws solid. */
function PanelDagEdgeView({
  id,
  sourceX,
  sourceY,
  targetX,
  targetY,
  sourcePosition,
  targetPosition,
  data,
}: EdgeProps) {
  const edge = data as PanelDagEdgeData | undefined;
  const critical = edge?.critical === true;
  const highlighted = edge?.highlighted === true;
  const [path] = getBezierPath({
    sourceX,
    sourceY,
    targetX,
    targetY,
    sourcePosition,
    targetPosition,
    curvature: 0.32,
  });
  let stroke = "var(--color-line-strong)";
  if (highlighted) stroke = "var(--color-fg-strong)";
  else if (critical) stroke = "var(--color-fg-2)";
  else if (edge?.dimmed) stroke = "var(--color-line-soft)";
  return (
    <BaseEdge
      id={id}
      path={path}
      style={{
        stroke,
        strokeWidth: highlighted ? 2 : critical ? 1.75 : 1.2,
        strokeDasharray: critical || highlighted ? undefined : "3 3",
      }}
    />
  );
}

const NODE_TYPES: NodeTypes = { panelDagNode: PanelDagNodeView };
const EDGE_TYPES: EdgeTypes = { panelDagEdge: PanelDagEdgeView };

export interface PanelDagCanvasProps {
  label: string;
  layout: PanelDagLayout;
  /** Changes when the visible set changes, so the canvas fits again. */
  layoutKey: string;
  onSelect: (id: string | null) => void;
  onHover: (id: string | null) => void;
}

/**
 * The read-only dependency map: it fits a 390 to 480 px panel at a readable zoom and grows
 * taller; a map wider than the canvas at readable zoom pans sideways with an edge fade instead.
 */
export function PanelDagCanvas({
  label,
  layout,
  layoutKey,
  onSelect,
  onHover,
}: PanelDagCanvasProps) {
  const locale = useLocale();

  const { resolvedTheme } = useThemePreference();
  const [ref, bounds] = useMeasure<HTMLElement>();
  const pannable = bounds.width > 0 && layout.width * MIN_READABLE_ZOOM > bounds.width - 16;
  return (
    <figure
      aria-label={label}
      className="relative m-0 w-full overflow-hidden rounded-lg border border-line bg-canvas"
      data-pannable={pannable ? "true" : undefined}
      data-slot="panel-dag-canvas"
      ref={ref}
      style={{ ...FLOW_TOKEN_STYLE, height: layout.height }}
    >
      <ReactFlow
        defaultViewport={pannable ? { x: 2, y: 2, zoom: 0.92 } : undefined}
        edgeTypes={EDGE_TYPES}
        edges={layout.edges}
        edgesReconnectable={false}
        elementsSelectable
        fitView={!pannable}
        fitViewOptions={{ padding: 0.06, minZoom: MIN_READABLE_ZOOM, maxZoom: 1 }}
        forceColorMode={resolvedTheme}
        key={`${layoutKey}-${pannable ? "pan" : "fit"}`}
        maxZoom={1.2}
        minZoom={MIN_READABLE_ZOOM}
        nodeTypes={NODE_TYPES}
        nodes={layout.nodes}
        nodesConnectable={false}
        nodesDraggable={false}
        onNodeClick={(_event, node) => onSelect(node.id)}
        onNodeMouseEnter={(_event, node) => onHover(node.id)}
        onNodeMouseLeave={() => onHover(null)}
        onPaneClick={() => onSelect(null)}
        panOnDrag={pannable}
        panOnScroll={false}
        preventScrolling={false}
        proOptions={{ hideAttribution: true }}
        translateExtent={
          pannable
            ? [
                [-16, -12],
                [layout.width + 24, layout.height + 16],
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
            {m.panels_drag_to_pan({}, { locale })}
          </span>
        </>
      ) : null}
    </figure>
  );
}
