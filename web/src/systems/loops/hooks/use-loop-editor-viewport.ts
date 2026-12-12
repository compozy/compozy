import { useEffect, useEffectEvent, useRef } from "react";
import { useReducedMotionConfig } from "motion/react";
import { useReactFlow, useReactFlowStoreApi, type Rect, type ViewportStore } from "@xyflow/react";

import type { EditorEdge, EditorNode } from "../lib/codec";
import { EDITOR_NODE_HEIGHT, EDITOR_NODE_WIDTH, editorNodeHeight } from "../lib/loop-editor-layout";

/** React Flow reports pane dimensions in pixels and tests intersections in graph coordinates. */
function visibleGraphRect({ width, height, transform: [x, y, zoom] }: ViewportStore): Rect {
  return { x: -x / zoom, y: -y / zoom, width: width / zoom, height: height / zoom };
}

/** On each axis show the whole node, or the whole pane's worth of an oversized node. */
function showsUsableNode(view: Rect, node: Rect): boolean {
  const viewRight = view.x + view.width;
  const viewBottom = view.y + view.height;
  const nodeRight = node.x + node.width;
  const nodeBottom = node.y + node.height;
  const fitsWidth =
    node.width <= view.width
      ? node.x >= view.x && nodeRight <= viewRight
      : node.x <= view.x && nodeRight >= viewRight;
  const fitsHeight =
    node.height <= view.height
      ? node.y >= view.y && nodeBottom <= viewBottom
      : node.y <= view.y && nodeBottom >= viewBottom;
  return fitsWidth && fitsHeight;
}

/** Translate drop positions and manage resize recovery and explicit node reveals at the current zoom. */
export function useLoopEditorViewport(
  nodes: readonly EditorNode[],
  selectedNodeId: string | null,
  revealSeq: number
) {
  const { getIntersectingNodes, getNodesBounds, getZoom, screenToFlowPosition, setCenter } =
    useReactFlow<EditorNode, EditorEdge>();
  const { viewportStore } = useReactFlowStoreApi();
  const reducedMotion = useReducedMotionConfig();
  const lastHandledSeq = useRef(0);

  const recoverVisibleNode = useEffectEvent((next: ViewportStore, previous: ViewportStore) => {
    if (next.paneDragging) return;
    if (next.width >= previous.width && next.height >= previous.height) return;
    if (!previous.width || !previous.height || !next.width || !next.height) return;
    const view = visibleGraphRect(next);
    const remaining = getIntersectingNodes(view).filter(node => !node.hidden);
    // Preserve partial pans unless the resize completely displaced the selection
    // and left no other node fully in view.
    if (remaining.length > 0) {
      if (!selectedNodeId || remaining.some(node => node.id === selectedNodeId)) return;
      if (remaining.some(node => showsUsableNode(view, getNodesBounds([node.id])))) return;
    }

    // Never pull an offscreen selection back from a deliberate pan.
    const visible = getIntersectingNodes(visibleGraphRect(previous)).filter(node => !node.hidden);
    const selected = visible.find(node => node.id === selectedNodeId);
    const anchor = selected ?? (remaining.length === 0 ? visible[0] : undefined);
    if (!anchor) return;
    const bounds = getNodesBounds([anchor.id]);
    void setCenter(bounds.x + bounds.width / 2, bounds.y + bounds.height / 2, {
      zoom: next.transform[2],
    });
  });

  useEffect(() => viewportStore.subscribe(recoverVisibleNode), [viewportStore]);

  useEffect(() => {
    if (revealSeq === 0 || !selectedNodeId) return;
    if (revealSeq <= lastHandledSeq.current) return;
    const node = nodes.find(entry => entry.id === selectedNodeId);
    if (!node) return;
    lastHandledSeq.current = revealSeq;
    void setCenter(
      node.position.x + EDITOR_NODE_WIDTH / 2,
      node.position.y + editorNodeHeight(node) / 2,
      { duration: reducedMotion ? 0 : 200, zoom: getZoom() }
    );
  }, [getZoom, nodes, reducedMotion, revealSeq, selectedNodeId, setCenter]);

  const centeredPosition = (point: { x: number; y: number }) => {
    const flowPoint = screenToFlowPosition(point);
    return { x: flowPoint.x - EDITOR_NODE_WIDTH / 2, y: flowPoint.y - EDITOR_NODE_HEIGHT / 2 };
  };

  return { centeredPosition };
}
