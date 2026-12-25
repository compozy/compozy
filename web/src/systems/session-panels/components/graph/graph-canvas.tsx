/**
 * The read-only canvas of the Swarm graph, without the data of a panel: the look, the keyboard
 * route and the fit to the width. The caller places the nodes and draws them.
 */
import "@xyflow/react/style.css";
import {
  Background,
  BackgroundVariant,
  ReactFlow,
  type Edge,
  type EdgeTypes,
  type FitViewOptions,
  type Node,
  type NodeTypes,
} from "@xyflow/react";
import { useEffect, useId, useRef, type CSSProperties, type Ref } from "react";

import { useThemePreference } from "@/systems/theme";

// The Loop editor's token mapping, so both read-only canvases share one look.
const FLOW_TOKEN_STYLE = {
  "--xy-background-color-default": "var(--color-canvas)",
  "--xy-edge-stroke-default": "color-mix(in srgb, var(--color-fg) 20%, var(--color-canvas))",
  "--xy-edge-stroke-width-default": "1.5",
  "--xy-handle-background-color-default":
    "color-mix(in srgb, var(--color-fg) 24%, var(--color-canvas))",
  "--xy-handle-border-color-default": "var(--color-line)",
} as CSSProperties;

export interface GraphCanvasProps {
  label: string;
  nodes: Node[];
  edges: Edge[];
  nodeTypes: NodeTypes;
  edgeTypes: EdgeTypes;
  height: number;
  fitViewOptions: FitViewOptions;
  minZoom: number;
  maxZoom: number;
  /** A canvas that always shows everything: no pan and no zoom. */
  still?: boolean;
  /** The measured width. A change fits the graph again. */
  canvasWidth: number;
  measureRef?: Ref<HTMLElement>;
  dataSlot: string;
  onSelectNode: (id: string) => void;
  onSelectEdge: (id: string) => void;
  onHoverNode?: (id: string | null) => void;
  onClear: () => void;
}

export function GraphCanvas({
  label,
  nodes,
  edges,
  nodeTypes,
  edgeTypes,
  height,
  fitViewOptions,
  minZoom,
  maxZoom,
  still = false,
  canvasWidth,
  measureRef,
  dataSlot,
  onSelectNode,
  onSelectEdge,
  onHoverNode,
  onClear,
}: GraphCanvasProps) {
  const { resolvedTheme } = useThemePreference();
  const canvasId = useId();
  const refit = useRef<(() => void) | null>(null);
  useEffect(() => {
    // fitView handles mount. The flow's own resize observer updates dimensions only.
    if (canvasWidth > 0) refit.current?.();
  }, [canvasWidth]);
  return (
    <figure
      aria-label={label}
      className="relative m-0 w-full overflow-hidden border-y border-line-soft bg-canvas"
      onFocus={event => {
        const target = event.target;
        if (target.classList.contains("react-flow__node"))
          onHoverNode?.(target.getAttribute("data-id"));
      }}
      onBlur={() => onHoverNode?.(null)}
      onKeyDownCapture={event => {
        if (event.key !== "Enter" && event.key !== " ") return;
        const target = event.target;
        if (!(target instanceof Element)) return;
        const id = target.getAttribute("data-id");
        if (!id) return;
        // React Flow's default keyboard selection does not call its click handlers.
        if (target.classList.contains("react-flow__node")) onSelectNode(id);
        else if (target.classList.contains("react-flow__edge")) onSelectEdge(id);
        else return;
        event.preventDefault();
        event.stopPropagation();
      }}
      data-slot={dataSlot}
      ref={measureRef}
      style={{ ...FLOW_TOKEN_STYLE, height }}
    >
      <ReactFlow
        id={canvasId}
        deleteKeyCode={null}
        zoomOnScroll={false}
        preventScrolling={false}
        edgeTypes={edgeTypes}
        edges={edges}
        edgesReconnectable={false}
        elementsSelectable
        fitView
        fitViewOptions={fitViewOptions}
        onInit={flow => {
          refit.current = () => void flow.fitView(fitViewOptions);
        }}
        forceColorMode={resolvedTheme}
        maxZoom={maxZoom}
        minZoom={minZoom}
        nodeTypes={nodeTypes}
        nodes={nodes}
        nodesConnectable={false}
        nodesDraggable={false}
        onEdgeClick={(_event, edge) => onSelectEdge(edge.id)}
        onNodeClick={(_event, node) => onSelectNode(node.id)}
        onNodeMouseEnter={(_event, node) => onHoverNode?.(node.id)}
        onNodeMouseLeave={() => onHoverNode?.(null)}
        onPaneClick={onClear}
        proOptions={{ hideAttribution: true }}
        {...(still
          ? {
              panOnDrag: false,
              panOnScroll: false,
              zoomOnDoubleClick: false,
              zoomOnPinch: false,
            }
          : {})}
      >
        <Background gap={22} size={1} variant={BackgroundVariant.Dots} />
      </ReactFlow>
    </figure>
  );
}
