import { useState } from "react";

import { layoutPanelDag, panelDagModel } from "../lib/panel-dag-layout";
import type { PanelBlock } from "../types";

export type PanelDagView = "graph" | "table";

/** The group filter value that shows every node. */
export const PANEL_DAG_ALL_GROUPS = "all";

/**
 * The view state of one `dag` block: the Map or List view (`table_fallback` opens on the list),
 * the group and critical-chain filters, and the selected and hovered node. All of it is local:
 * the block is read-only and sends nothing to the program.
 */
export function usePanelDagBlock(block: PanelBlock) {
  const model = panelDagModel(block);
  const [view, setView] = useState<PanelDagView>(block.table_fallback ? "table" : "graph");
  const [groupFilter, setGroup] = useState(PANEL_DAG_ALL_GROUPS);
  const [criticalOnly, setCriticalOnly] = useState(block.critical_only === true);
  const [selectedId, setSelectedId] = useState<string | null>(null);
  const [hoveredId, setHoveredId] = useState<string | null>(null);

  // A group that left the tree on a later frame reads as no filter.
  const group = model.groups.includes(groupFilter) ? groupFilter : PANEL_DAG_ALL_GROUPS;
  const visible = model.nodes.filter(
    node =>
      (group === PANEL_DAG_ALL_GROUPS || node.group === group) &&
      (!criticalOnly || model.critical.has(node.id))
  );
  const selected = model.nodes.find(node => node.id === selectedId) ?? null;
  const layout =
    view === "graph" ? layoutPanelDag(model, visible, selected?.id ?? null, hoveredId) : null;

  return {
    model,
    visible,
    layout,
    view,
    setView,
    group,
    setGroup,
    criticalOnly,
    toggleCriticalOnly: () => setCriticalOnly(current => !current),
    selected,
    select: setSelectedId,
    toggleSelect: (id: string | null) =>
      setSelectedId(current => (id === null || current === id ? null : id)),
    hover: setHoveredId,
  };
}
