import { useMemo, useState } from "react";
import { NodeChangeset, type NodeChange } from "@xyflow/react";
import type { EditorNode } from "../lib/codec";
import type { LoopEnvironmentSpec } from "../types";

export interface CanvasNodesOptions {
  nodes: EditorNode[];
  /** The editor selects a node through a click, a lint report or a palette action. */
  selectedNodeId: string | null;
  onNodesChange: (changes: NodeChange<EditorNode>[]) => void;
  /** A read-only definition permits changes to positions in its annotation file. */
  readOnly: boolean;
  loopDefaultEnvironment?: LoopEnvironmentSpec;
}

export function useCanvasNodes({
  nodes,
  selectedNodeId,
  readOnly,
  loopDefaultEnvironment,
  onNodesChange,
}: CanvasNodesOptions) {
  // Pointer frames belong to the canvas. Only the final positions change the editable draft.
  const [drag, setDrag] = useState<NodeChange<EditorNode>[]>([]);
  const decorated = useMemo(
    () =>
      nodes.map(node => ({
        ...node,
        data: {
          ...node.data,
          loopDefaultEnvironment,
          readOnly,
          focused: node.id === selectedNodeId,
        },
      })),
    [nodes, loopDefaultEnvironment, readOnly, selectedNodeId]
  );
  const displayNodes = drag.length
    ? new NodeChangeset<EditorNode>(drag).applyTo(decorated)
    : decorated;
  const changeNodes = (changes: NodeChange<EditorNode>[]) => {
    const moving = changes.filter(change => change.type === "position" && change.dragging);
    if (moving.length > 0) setDrag(moving);
    else if (changes.some(change => change.type === "position" || change.type === "remove"))
      setDrag([]);
    const committed = changes.filter(change => change.type !== "position" || !change.dragging);
    if (committed.length > 0) onNodesChange(committed);
  };

  return { displayNodes, changeNodes };
}
