import * as m from "@compozy/i18n/messages/panels";
import { useLocale } from "@compozy/i18n/react";
import { useMeasure } from "@compozy/ui";
import { use, useState } from "react";

import { PanelGraphViewContext } from "../contexts/panel-block-context";
import {
  layoutPanelGraph,
  panelGraphDensity,
  panelGraphSheetSelection,
  placePanelGraph,
} from "../lib/panel-graph-layout";
import type { PanelBlock } from "../types";
import { usePanelBlockHost } from "./use-panel-block-host";
import { usePanelGraphSelection } from "./use-panel-graph-selection";

export type PanelGraphView = "graph" | "table";

/**
 * The view state of one `graph` block: the graph or table view, the selection, the measured
 * width and the placed layout. A `graph-tabs` parent owns the view; else the block owns it.
 */
export function usePanelGraphBlock(block: PanelBlock) {
  const locale = useLocale();

  const { sendEvent, onOpenSession } = usePanelBlockHost();
  const ownerView = use(PanelGraphViewContext);
  const [measureRef, bounds] = useMeasure<HTMLElement>();
  const [localView, setView] = useState<PanelGraphView>("graph");
  const feed = block.blocks?.find(child => child.type === "feed");
  const selection = usePanelGraphSelection(block.id, sendEvent, panelGraphSheetSelection(feed));
  const nodes = block.nodes ?? [];
  const edges = block.edges ?? [];
  const density = panelGraphDensity(nodes, edges, bounds.width);
  // Places depend on the data and the width only; hover and selection only restyle them.
  const placement = placePanelGraph(nodes, edges, density, ownerView !== null);
  return {
    ...selection,
    /** True when a `graph-tabs` parent draws the view switch and owns the view. */
    viewOwned: ownerView !== null,
    view: ownerView ?? localView,
    setView,
    feed,
    nodes,
    layout: layoutPanelGraph(nodes, placement, selection.selection, locale),
    label: block.table_label?.trim() || m.panels_links_between_nodes({}, { locale }),
    measureRef,
    canvasWidth: bounds.width,
    onOpenSession,
  };
}
