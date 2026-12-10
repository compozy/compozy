import { useState } from "react";

/** Hovered and selected member nodes for the Mention Graph. Selecting a node clears the edge. */
export function useGraphNodeSelection(onSelectEdgeId: (id: string | null) => void) {
  const [hoveredNodeId, setHoveredNodeId] = useState<string | null>(null);
  const [selectedNodeId, setSelectedNodeId] = useState<string | null>(null);
  return {
    hoveredNodeId,
    setHoveredNodeId,
    selectedNodeId,
    setSelectedNodeId,
    toggleNode: (id: string) => {
      onSelectEdgeId(null);
      setSelectedNodeId(prev => (prev === id ? null : id));
    },
    clearSelection: () => {
      onSelectEdgeId(null);
      setSelectedNodeId(null);
    },
  };
}
