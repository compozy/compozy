import * as m from "@compozy/i18n/messages/loops";
import { useLocale } from "@compozy/i18n/react";
import { useMemo, type CSSProperties, type MouseEvent as ReactMouseEvent } from "react";
import {
  Background,
  BackgroundVariant,
  ReactFlow,
  type Connection,
  type EdgeChange,
  type EdgeTypes,
  type IsValidConnection,
  type NodeTypes,
  type OnConnectEnd,
} from "@xyflow/react";

import "@xyflow/react/style.css";

import { useThemePreference } from "@/systems/theme";

import { useCanvasNodes, type CanvasNodesOptions } from "../../hooks/use-canvas-nodes";
import { useLoopEditorViewport } from "../../hooks/use-loop-editor-viewport";
import type { EditorEdge, EditorNode } from "../../lib/codec";
import {
  EDITOR_MIN_READABLE_ZOOM,
  LOOP_EDITOR_FIT_VIEW_OPTIONS,
} from "../../lib/loop-editor-layout";
import { buildDisplayEdges, LOOP_EDITOR_EDGE_TYPE } from "../../lib/loop-editor-route-edges";
import type { LoopEditorConnectionDrop } from "../../lib/loop-editor-types";

import { LoopEditorEdge } from "./loop-editor-edge";
import { LoopEditorNode } from "./loop-editor-node";

const nodeTypes: NodeTypes = { loopNode: LoopEditorNode };
const edgeTypes: EdgeTypes = { [LOOP_EDITOR_EDGE_TYPE]: LoopEditorEdge };
const isValidConnection: IsValidConnection<EditorEdge> = connection =>
  connection.source !== connection.target;

const PANE_CLASS = "react-flow__pane";

const FLOW_TOKEN_STYLE = {
  "--xy-background-color-default": "var(--color-canvas)",
  "--xy-edge-stroke-default": "color-mix(in srgb, var(--color-fg) 20%, var(--color-canvas))",
  "--xy-edge-stroke-width-default": "1.5",
  "--xy-handle-background-color-default":
    "color-mix(in srgb, var(--color-fg) 24%, var(--color-canvas))",
  "--xy-handle-border-color-default": "var(--color-line)",
} as CSSProperties;

interface LoopEditorCanvasProps extends CanvasNodesOptions {
  edges: EditorEdge[];
  /** Bumped only by Reveal node so the canvas can pan without storing a flow handle. */
  revealSeq: number;
  onEdgesChange: (changes: EdgeChange<EditorEdge>[]) => void;
  onConnect: (connection: Connection) => void;
  onSelectNode: (id: string | null) => void;

  onNodesDelete?: (deleted: EditorNode[]) => void;

  onConnectDropped?: (drop: LoopEditorConnectionDrop) => void;

  onQuickAdd?: (position: { x: number; y: number }) => void;
}

function releasePoint(event: MouseEvent | TouchEvent): { x: number; y: number } | null {
  if ("changedTouches" in event) {
    const touch = event.changedTouches[0];
    return touch ? { x: touch.clientX, y: touch.clientY } : null;
  }
  return { x: event.clientX, y: event.clientY };
}

export function LoopEditorCanvas({
  nodes,
  edges,
  selectedNodeId,
  revealSeq,
  onNodesChange,
  onEdgesChange,
  onConnect,
  onSelectNode,
  onNodesDelete,
  onConnectDropped,
  onQuickAdd,
  readOnly,
  loopDefaultEnvironment,
}: LoopEditorCanvasProps) {
  const locale = useLocale();

  const { centeredPosition } = useLoopEditorViewport(nodes, selectedNodeId, revealSeq);
  const { resolvedTheme } = useThemePreference();
  const { displayNodes, changeNodes } = useCanvasNodes({
    nodes,
    selectedNodeId,
    readOnly,
    loopDefaultEnvironment,
    onNodesChange,
  });
  const displayEdges = useMemo(
    () =>
      buildDisplayEdges(
        edges,
        nodes,
        {
          readOnly,
          onDelete: edgeId => onEdgesChange([{ id: edgeId, type: "remove" }]),
        },
        locale
      ),
    [edges, nodes, readOnly, onEdgesChange, locale]
  );

  const handleConnectEnd: OnConnectEnd = (event, connectionState) => {
    if (readOnly || !onConnectDropped) return;

    if (connectionState.isValid || connectionState.toNode !== null) return;
    const source = connectionState.fromNode?.id;
    if (!source) return;
    const point = releasePoint(event);
    if (!point) return;
    const drop = { source, point, position: centeredPosition(point) };
    window.setTimeout(() => onConnectDropped(drop), 0);
  };

  const handleDoubleClick = (event: ReactMouseEvent<HTMLDivElement>) => {
    if (!onQuickAdd) return;

    if (!(event.target instanceof Element) || !event.target.classList.contains(PANE_CLASS)) return;
    onQuickAdd(centeredPosition({ x: event.clientX, y: event.clientY }));
  };

  return (
    <ReactFlow
      forceColorMode={resolvedTheme}
      nodes={displayNodes}
      edges={displayEdges}
      nodeTypes={nodeTypes}
      edgeTypes={edgeTypes}
      onNodesChange={changes => changeNodes(changes.toArray())}
      onEdgesChange={changes => onEdgesChange(changes.toArray())}
      onNodesDelete={onNodesDelete}
      onConnect={onConnect}
      onConnectEnd={handleConnectEnd}
      onDoubleClickCapture={handleDoubleClick}
      isValidConnection={isValidConnection}
      nodesConnectable={!readOnly}
      edgesReconnectable={!readOnly}
      deleteKeyCode={readOnly ? null : ["Backspace", m.loops_delete({}, { locale })]}
      onNodeClick={(_event, node) => onSelectNode(node.id)}
      onPaneClick={() => onSelectNode(null)}

      fitView
      fitViewOptions={LOOP_EDITOR_FIT_VIEW_OPTIONS}
      elevateEdgesOnSelect={false}
      minZoom={EDITOR_MIN_READABLE_ZOOM}
      maxZoom={1.6}
      proOptions={{ hideAttribution: true }}
      data-testid="loop-editor-canvas"
      style={FLOW_TOKEN_STYLE}
    >
      <Background variant={BackgroundVariant.Dots} gap={22} size={1} className="opacity-60" />
    </ReactFlow>
  );
}
