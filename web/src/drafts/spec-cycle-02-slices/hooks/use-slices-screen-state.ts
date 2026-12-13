import { useState } from "react";

import type { SpecSliceLayer } from "../../spec-cycle-shared/model";

export type SlicesLayerFilter = "all" | SpecSliceLayer;

export function useSlicesScreenState(defaults: {
  view?: "graph" | "table";
  selectedId?: string | null;
  criticalOnly?: boolean;
}) {
  const [panelOpen, setPanelOpen] = useState(true);
  const [filesOpen, setFilesOpen] = useState(false);
  const [view, setView] = useState<"graph" | "table">(defaults.view ?? "graph");
  const [layer, setLayer] = useState<SlicesLayerFilter>("all");
  const [criticalOnly, setCriticalOnly] = useState(defaults.criticalOnly ?? false);
  const [selectedId, setSelectedId] = useState<string | null>(defaults.selectedId ?? null);
  const [hoveredId, setHoveredId] = useState<string | null>(null);

  return {
    panelOpen,
    setPanelOpen,
    filesOpen,
    setFilesOpen,
    view,
    setView,
    layer,
    setLayer,
    criticalOnly,
    toggleCriticalOnly: () => setCriticalOnly(prev => !prev),
    selectedId,
    setSelectedId,
    toggleSelect: (id: string | null) => setSelectedId(prev => (prev === id ? null : id)),
    hoveredId,
    setHoveredId,
  };
}
